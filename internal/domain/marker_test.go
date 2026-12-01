package domain_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

func ref(txn string, n int) domain.AttemptRef {
	return domain.AttemptRef{Txn: domain.TxnID(txn), Number: n}
}

func attempt(txn string, n int, o domain.Outcome) domain.Attempt {
	return domain.Attempt{Txn: domain.TxnID(txn), Number: n, Outcome: o}
}

func final(markers ...domain.AttemptRef) domain.FinalState {
	return domain.FinalState{ReadVersion: 2 * domain.MaxTxnLifeVersions, Markers: markers}
}

func TestAttemptRef_StringMatchesWrittenValue(t *testing.T) {
	spec := domain.TxnSpec{ID: "c3-17"}
	if got, want := ref("c3-17", 2).String(), string(spec.Value(2)); got != want {
		t.Fatalf("String() = %q, want the written value %q", got, want)
	}
}

func TestParseAttemptRef_RoundTrip(t *testing.T) {
	got, err := domain.ParseAttemptRef("c3-17/2")
	if err != nil {
		t.Fatal(err)
	}
	if got != ref("c3-17", 2) {
		t.Fatalf("ParseAttemptRef = %+v", got)
	}
}

func TestParseAttemptRef_RejectsGarbage(t *testing.T) {
	for _, s := range []string{"", "c3-17", "c3-17/", "/2", "c3-17/x", "c3-17/0", "c3-17/+1", "c3-17/01"} {
		if _, err := domain.ParseAttemptRef(s); !errors.Is(err, domain.ErrBadAttemptRef) {
			t.Errorf("ParseAttemptRef(%q) error = %v, want ErrBadAttemptRef", s, err)
		}
	}
}

func TestResolve_UnknownWithMarkerIsApplied(t *testing.T) {
	history := []domain.Attempt{attempt("c0-0", 1, domain.OutcomeUnknown)}

	r := domain.Resolve(history, final(ref("c0-0", 1)))

	if !slices.Equal(r.UnknownApplied, []domain.AttemptRef{ref("c0-0", 1)}) || len(r.UnknownNotApplied) != 0 {
		t.Fatalf("resolution = %+v, want c0-0/1 applied", r)
	}
}

func TestResolve_UnknownWithoutMarkerIsNotApplied(t *testing.T) {
	history := []domain.Attempt{attempt("c0-0", 1, domain.OutcomeUnknown)}

	r := domain.Resolve(history, final())

	if !slices.Equal(r.UnknownNotApplied, []domain.AttemptRef{ref("c0-0", 1)}) || len(r.UnknownApplied) != 0 {
		t.Fatalf("resolution = %+v, want c0-0/1 not applied", r)
	}
}

func TestResolve_CommittedWithoutMarkerIsReported(t *testing.T) {
	history := []domain.Attempt{attempt("c0-0", 1, domain.OutcomeCommitted)}

	r := domain.Resolve(history, final())

	if !slices.Equal(r.CommittedWithoutMarker, []domain.AttemptRef{ref("c0-0", 1)}) || r.Consistent() {
		t.Fatalf("resolution = %+v, want c0-0/1 reported as lost", r)
	}
}

func TestResolve_RejectedWithMarkerIsReported(t *testing.T) {
	history := []domain.Attempt{
		attempt("c0-0", 1, domain.OutcomeConflict),
		attempt("c1-0", 1, domain.OutcomeAborted),
	}

	r := domain.Resolve(history, final(ref("c0-0", 1), ref("c1-0", 1)))

	want := []domain.AttemptRef{ref("c0-0", 1), ref("c1-0", 1)}
	if !slices.Equal(r.RejectedWithMarker, want) || r.Consistent() {
		t.Fatalf("resolution = %+v, want both rejected attempts reported", r)
	}
}

func TestResolve_OrphanMarkerIsReported(t *testing.T) {
	r := domain.Resolve(nil, final(ref("c9-9", 1)))

	if !slices.Equal(r.OrphanMarkers, []domain.AttemptRef{ref("c9-9", 1)}) || r.Consistent() {
		t.Fatalf("resolution = %+v, want orphan marker reported", r)
	}
}

func TestResolve_ConsistentHistory(t *testing.T) {
	history := []domain.Attempt{
		attempt("c0-0", 1, domain.OutcomeConflict),
		attempt("c0-0", 2, domain.OutcomeCommitted),
		attempt("c1-0", 1, domain.OutcomeUnknown),
		attempt("c1-0", 2, domain.OutcomeCommitted),
		attempt("c2-0", 1, domain.OutcomeAborted),
	}
	r := domain.Resolve(history, final(ref("c0-0", 2), ref("c1-0", 2)))

	if !r.Consistent() || r.CommittedAttempts != 2 || len(r.UnknownNotApplied) != 1 {
		t.Fatalf("resolution = %+v, want consistent with 2 committed and 1 unknown not applied", r)
	}
}

func TestUnmarkedFinalValues_ReportsValuesOfAttemptsWithoutMarker(t *testing.T) {
	state := domain.FinalState{
		Keys: []domain.Observation{
			{Key: "k0000000"},
			{Key: "k0000001", Value: "c0-0/2"},
			{Key: "k0000002", Value: "c1-0/1"},
			{Key: "k0000003", Value: "garbage"},
		},
		Markers: []domain.AttemptRef{ref("c0-0", 2)},
	}

	got := domain.UnmarkedFinalValues(state)

	want := []domain.Observation{{Key: "k0000002", Value: "c1-0/1"}, {Key: "k0000003", Value: "garbage"}}
	if !slices.Equal(got, want) {
		t.Fatalf("UnmarkedFinalValues = %+v, want %+v", got, want)
	}
}

func TestResolve_UnknownWithoutMarkerInsideLifeWindowIsUnresolved(t *testing.T) {
	a := attempt("c0-0", 1, domain.OutcomeUnknown)
	a.ReadVersion = 100
	state := domain.FinalState{ReadVersion: 100 + domain.MaxTxnLifeVersions}

	r := domain.Resolve([]domain.Attempt{a}, state)

	if !slices.Equal(r.UnknownUnresolved, []domain.AttemptRef{ref("c0-0", 1)}) || len(r.UnknownNotApplied) != 0 || r.Conclusive() {
		t.Fatalf("resolution = %+v, want c0-0/1 unresolved and the run inconclusive", r)
	}
}

func TestResolve_UnknownWithMarkerInsideLifeWindowIsApplied(t *testing.T) {
	a := attempt("c0-0", 1, domain.OutcomeUnknown)
	a.ReadVersion = 100
	state := domain.FinalState{ReadVersion: 101, Markers: []domain.AttemptRef{ref("c0-0", 1)}}

	r := domain.Resolve([]domain.Attempt{a}, state)

	if !slices.Equal(r.UnknownApplied, []domain.AttemptRef{ref("c0-0", 1)}) || !r.Conclusive() {
		t.Fatalf("resolution = %+v, want c0-0/1 applied: a visible marker is final", r)
	}
}

func TestResolve_UnrecognizedOutcomeIsReported(t *testing.T) {
	r := domain.Resolve([]domain.Attempt{attempt("c0-0", 1, "pending")}, final())

	if !slices.Equal(r.UnrecognizedOutcome, []domain.AttemptRef{ref("c0-0", 1)}) || r.Consistent() {
		t.Fatalf("resolution = %+v, want the unrecognized outcome reported", r)
	}
}
