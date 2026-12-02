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
	txn    TxnID
	number int
}

func NewAttemptRef(txn TxnID, number int) (AttemptRef, error) {
	if txn == "" || strings.ContainsRune(string(txn), '/') || number < 1 {
		return AttemptRef{}, fmt.Errorf("txn %q attempt %d: %w", txn, number, ErrBadAttemptRef)
	}
	return AttemptRef{txn: txn, number: number}, nil
}

func ParseAttemptRef(s string) (AttemptRef, error) {
	i := strings.LastIndexByte(s, '/')
	if i < 0 {
		return AttemptRef{}, fmt.Errorf("parse %q: %w", s, ErrBadAttemptRef)
	}
	n, err := strconv.Atoi(s[i+1:])
	if err != nil || strconv.Itoa(n) != s[i+1:] {
		return AttemptRef{}, fmt.Errorf("parse %q: %w", s, ErrBadAttemptRef)
	}
	return NewAttemptRef(TxnID(s[:i]), n)
}

func (r AttemptRef) Txn() TxnID { return r.txn }

func (r AttemptRef) Number() int { return r.number }

func (r AttemptRef) String() string {
	return fmt.Sprintf("%s/%d", r.txn, r.number)
}

func (r AttemptRef) Value() Value { return Value(r.String()) }

func (r AttemptRef) compare(o AttemptRef) int {
	return cmp.Or(cmp.Compare(r.txn, o.txn), cmp.Compare(r.number, o.number))
}

func (s TxnSpec) Ref(attempt int) AttemptRef {
	return AttemptRef{txn: s.ID, number: attempt}
}

func (a *Attempt) Ref() AttemptRef {
	return AttemptRef{txn: a.Txn, number: a.Number}
}

type FinalState struct {
	ReadVersion int64
	Keys        []Observation
	Markers     []AttemptRef
}

type Resolution struct {
	CommittedAttempts      int
	MaxAttemptReadVersion  int64
	UnknownApplied         []AttemptRef
	UnknownNotApplied      []AttemptRef
	UnknownUnresolved      []AttemptRef
	CommittedWithoutMarker []AttemptRef
	RejectedWithMarker     []AttemptRef
	OrphanMarkers          []AttemptRef
	UnrecognizedOutcome    []AttemptRef
	UnmarkedFinalValues    []Observation
	DoubleApplied          []TxnID
}

func (r *Resolution) Consistent() bool {
	return len(r.CommittedWithoutMarker) == 0 && len(r.RejectedWithMarker) == 0 &&
		len(r.OrphanMarkers) == 0 && len(r.UnrecognizedOutcome) == 0 && len(r.UnmarkedFinalValues) == 0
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
	written := make(map[Observation]bool)
	applied := make(map[TxnID]int)
	for i := range history {
		a := &history[i]
		ref := a.Ref()
		journaled[ref] = true
		r.MaxAttemptReadVersion = max(r.MaxAttemptReadVersion, a.ReadVersion)
		settled := state.ReadVersion > a.ReadVersion+MaxTxnLifeVersions
		if r.classify(a.Outcome, ref, present[ref], settled) {
			applied[a.Txn]++
			for _, w := range a.Writes {
				written[w] = true
			}
		}
	}
	for _, m := range state.Markers {
		if !journaled[m] {
			r.OrphanMarkers = append(r.OrphanMarkers, m)
		}
	}
	slices.SortFunc(r.OrphanMarkers, AttemptRef.compare)
	for txn, n := range applied {
		if n > 1 {
			r.DoubleApplied = append(r.DoubleApplied, txn)
		}
	}
	slices.Sort(r.DoubleApplied)
	r.UnmarkedFinalValues = unmarkedFinalValues(state.Keys, present, written)
	return r
}

func (r *Resolution) classify(o Outcome, ref AttemptRef, marked, settled bool) bool {
	switch o {
	case OutcomeCommitted:
		r.CommittedAttempts++
		if !marked {
			r.CommittedWithoutMarker = append(r.CommittedWithoutMarker, ref)
		}
		return true
	case OutcomeUnknown:
		switch {
		case marked:
			r.UnknownApplied = append(r.UnknownApplied, ref)
			return true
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
	return false
}

func unmarkedFinalValues(keys []Observation, present map[AttemptRef]bool, written map[Observation]bool) []Observation {
	var unmarked []Observation
	for _, o := range keys {
		if o.Value == "" {
			continue
		}
		writer, err := ParseAttemptRef(string(o.Value))
		if err != nil || !present[writer] || !written[o] {
			unmarked = append(unmarked, o)
		}
	}
	return unmarked
}
