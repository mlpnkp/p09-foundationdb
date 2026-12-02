package domain_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

func ref(txn string, n int) domain.AttemptRef {
	r, err := domain.NewAttemptRef(domain.TxnID(txn), n)
	if err != nil {
		panic(err)
	}
	return r
}

func attempt(txn string, n int, o domain.Outcome) domain.Attempt {
	return domain.Attempt{Txn: domain.TxnID(txn), Number: n, Outcome: o}
}

func final(markers ...domain.AttemptRef) domain.FinalState {
	return domain.FinalState{ReadVersion: 2 * domain.MaxTxnLifeVersions, Markers: markers}
}

func TestAttemptRef_StringMatchesWrittenValue(t *testing.T) {
	spec := domain.TxnSpec{ID: "c3-17"}
	if got, want := ref("c3-17", 2).String(), string(spec.Value(2)); got != want || ref("c3-17", 2).Value() != spec.Value(2) {
		t.Fatalf("String() = %q, want the written value %q", got, want)
	}
}

func TestNewAttemptRef_RejectsBadInput(t *testing.T) {
	cases := []struct {
		txn domain.TxnID
		n   int
	}{{"", 1}, {"c0-0", 0}, {"c0/0", 1}}
	for _, tc := range cases {
		if _, err := domain.NewAttemptRef(tc.txn, tc.n); !errors.Is(err, domain.ErrBadAttemptRef) {
			t.Errorf("NewAttemptRef(%q, %d) error = %v, want ErrBadAttemptRef", tc.txn, tc.n, err)
		}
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

func TestResolve_FinalValueOfUnmarkedOrForeignWriterIsReported(t *testing.T) {
	wrote := func(txn string, n int, keys ...domain.Key) domain.Attempt {
		a := attempt(txn, n, domain.OutcomeCommitted)
		for _, k := range keys {
			a.Writes = append(a.Writes, domain.Observation{Key: k, Value: ref(txn, n).Value()})
		}
		return a
	}
	history := []domain.Attempt{wrote("c0-0", 2, "k0000001"), wrote("c1-0", 1, "k0000002")}
	state := final(ref("c0-0", 2), ref("c1-0", 1))
	state.Keys = []domain.Observation{
		{Key: "k0000000"},
		{Key: "k0000001", Value: "c0-0/2"},
		{Key: "k0000003", Value: "c1-0/1"},
		{Key: "k0000004", Value: "c9-9/1"},
		{Key: "k0000005", Value: "garbage"},
	}

	r := domain.Resolve(history, state)

	want := []domain.Observation{
		{Key: "k0000003", Value: "c1-0/1"},
		{Key: "k0000004", Value: "c9-9/1"},
		{Key: "k0000005", Value: "garbage"},
	}
	if !slices.Equal(r.UnmarkedFinalValues, want) || r.Consistent() {
		t.Fatalf("UnmarkedFinalValues = %+v, want %+v and an inconsistent history", r.UnmarkedFinalValues, want)
	}
}

func TestResolve_DoubleAppliedTxnIsReported(t *testing.T) {
	history := []domain.Attempt{
		attempt("c0-0", 1, domain.OutcomeUnknown),
		attempt("c0-0", 2, domain.OutcomeCommitted),
		attempt("c1-0", 1, domain.OutcomeUnknown),
		attempt("c1-0", 2, domain.OutcomeCommitted),
	}

	r := domain.Resolve(history, final(ref("c0-0", 1), ref("c0-0", 2), ref("c1-0", 2)))

	if !slices.Equal(r.DoubleApplied, []domain.TxnID{"c0-0"}) || !r.Consistent() {
		t.Fatalf("DoubleApplied = %v, want [c0-0] in a consistent history", r.DoubleApplied)
	}
}

func TestResolve_ReportsMaxAttemptReadVersion(t *testing.T) {
	a, b := attempt("c0-0", 1, domain.OutcomeCommitted), attempt("c1-0", 1, domain.OutcomeConflict)
	a.ReadVersion, b.ReadVersion = 7, 9

	r := domain.Resolve([]domain.Attempt{a, b}, final(ref("c0-0", 1)))

	if r.MaxAttemptReadVersion != 9 {
		t.Fatalf("MaxAttemptReadVersion = %d, want 9", r.MaxAttemptReadVersion)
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
