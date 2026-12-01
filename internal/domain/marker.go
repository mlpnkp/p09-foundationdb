package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

var ErrBadAttemptRef = errors.New("bad attempt ref")

const MaxTxnLifeVersions = 5_000_000

type AttemptRef struct {
	Txn    TxnID
	Number int
}

func (r AttemptRef) String() string {
	return fmt.Sprintf("%s/%d", r.Txn, r.Number)
}

func ParseAttemptRef(s string) (AttemptRef, error) {
	i := strings.LastIndexByte(s, '/')
	if i <= 0 {
		return AttemptRef{}, fmt.Errorf("parse %q: %w", s, ErrBadAttemptRef)
	}
	n, err := strconv.Atoi(s[i+1:])
	if err != nil || n < 1 || strconv.Itoa(n) != s[i+1:] {
		return AttemptRef{}, fmt.Errorf("parse %q: %w", s, ErrBadAttemptRef)
	}
	return AttemptRef{Txn: TxnID(s[:i]), Number: n}, nil
}

func (a *Attempt) Ref() AttemptRef {
	return AttemptRef{Txn: a.Txn, Number: a.Number}
}

type FinalState struct {
	ReadVersion int64
	Keys        []Observation
	Markers     []AttemptRef
}

type Resolution struct {
	CommittedAttempts      int
	UnknownApplied         []AttemptRef
	UnknownNotApplied      []AttemptRef
	CommittedWithoutMarker []AttemptRef
	RejectedWithMarker     []AttemptRef
	OrphanMarkers          []AttemptRef
	UnknownUnresolved      []AttemptRef
	UnrecognizedOutcome    []AttemptRef
}

func (r *Resolution) Consistent() bool {
	return len(r.CommittedWithoutMarker) == 0 && len(r.RejectedWithMarker) == 0 &&
		len(r.OrphanMarkers) == 0 && len(r.UnrecognizedOutcome) == 0
}

func (r *Resolution) Conclusive() bool {
	return len(r.UnknownUnresolved) == 0
}

func Resolve(history []Attempt, state FinalState) Resolution {
	present := make(map[AttemptRef]bool, len(state.Markers))
	for _, m := range state.Markers {
		present[m] = true
	}
	var r Resolution
	journaled := make(map[AttemptRef]bool, len(history))
	for i := range history {
		a := &history[i]
		ref := a.Ref()
		journaled[ref] = true
		settled := state.ReadVersion > a.ReadVersion+MaxTxnLifeVersions
		r.classify(a.Outcome, ref, present[ref], settled)
	}
	for _, m := range state.Markers {
		if !journaled[m] {
			r.OrphanMarkers = append(r.OrphanMarkers, m)
		}
	}
	slices.SortFunc(r.OrphanMarkers, func(a, b AttemptRef) int {
		return cmp.Compare(a.String(), b.String())
	})
	return r
}

func (r *Resolution) classify(o Outcome, ref AttemptRef, marked, settled bool) {
	switch o {
	case OutcomeCommitted:
		r.CommittedAttempts++
		if !marked {
			r.CommittedWithoutMarker = append(r.CommittedWithoutMarker, ref)
		}
	case OutcomeUnknown:
		switch {
		case marked:
			r.UnknownApplied = append(r.UnknownApplied, ref)
		case settled:
			r.UnknownNotApplied = append(r.UnknownNotApplied, ref)
		default:
			r.UnknownUnresolved = append(r.UnknownUnresolved, ref)
		}
	case OutcomeConflict, OutcomeAborted:
		if marked {
			r.RejectedWithMarker = append(r.RejectedWithMarker, ref)
		}
	default:
		r.UnrecognizedOutcome = append(r.UnrecognizedOutcome, ref)
	}
}

func UnmarkedFinalValues(s FinalState) []Observation {
	present := make(map[AttemptRef]bool, len(s.Markers))
	for _, m := range s.Markers {
		present[m] = true
	}
	var unmarked []Observation
	for _, o := range s.Keys {
		if o.Value == "" {
			continue
		}
		writer, err := ParseAttemptRef(string(o.Value))
		if err != nil || !present[writer] {
			unmarked = append(unmarked, o)
		}
	}
	return unmarked
}
