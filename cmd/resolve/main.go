package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/mlpnkp/p09-foundationdb/internal/adapter/jsonl"
	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

var (
	errInconsistent = errors.New("markers disagree with the journal")
	errInconclusive = errors.New("unknown attempts without marker are still inside the FDB transaction life window")
)

type report struct {
	Journal                string   `json:"journal"`
	Final                  string   `json:"final"`
	FinalReadVersion       int64    `json:"final_read_version"`
	HotKeys                int      `json:"hot_keys"`
	HotKeysWritten         int      `json:"hot_keys_written"`
	Attempts               int      `json:"attempts"`
	Markers                int      `json:"markers"`
	CommittedAttempts      int      `json:"committed_attempts"`
	UnknownApplied         []string `json:"unknown_applied"`
	UnknownNotApplied      []string `json:"unknown_not_applied"`
	CommittedWithoutMarker []string `json:"committed_without_marker"`
	RejectedWithMarker     []string `json:"rejected_with_marker"`
	OrphanMarkers          []string `json:"orphan_markers"`
	UnmarkedFinalValues    []string `json:"unmarked_final_values"`
	DoubleApplied          []string `json:"double_applied_txns"`
	UnknownUnresolved      []string `json:"unknown_unresolved"`
	UnrecognizedOutcome    []string `json:"unrecognized_outcome"`
	MaxAttemptReadVersion  int64    `json:"max_attempt_read_version"`
	Consistent             bool     `json:"consistent"`
	Conclusive             bool     `json:"conclusive"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "resolve:", err)
		os.Exit(1)
	}
}

func run() error {
	journalPath := flag.String("journal", "", "journal of attempts, JSONL")
	finalPath := flag.String("final", "", "final state written by loadgen, JSONL")
	outPath := flag.String("out", "", "resolution report, JSON")
	flag.Parse()

	history, err := jsonl.ReadAllFile(*journalPath)
	if err != nil {
		return err
	}
	state, err := jsonl.ReadFinalFile(*finalPath)
	if err != nil {
		return err
	}
	resolution := domain.Resolve(history, state)
	r := newReport(*journalPath, *finalPath, history, &state, &resolution)
	if *outPath != "" {
		if err := writeReport(*outPath, &r); err != nil {
			return err
		}
	}
	printReport(&r)
	if !r.Consistent {
		return errInconsistent
	}
	if !r.Conclusive {
		return errInconclusive
	}
	return nil
}

func newReport(journalPath, finalPath string, history []domain.Attempt, state *domain.FinalState, res *domain.Resolution) report {
	written := 0
	for _, o := range state.Keys {
		if o.Value != "" {
			written++
		}
	}
	unmarked := make([]string, 0, len(res.UnmarkedFinalValues))
	for _, o := range res.UnmarkedFinalValues {
		unmarked = append(unmarked, fmt.Sprintf("%s=%s", o.Key, o.Value))
	}
	double := make([]string, 0, len(res.DoubleApplied))
	for _, txn := range res.DoubleApplied {
		double = append(double, string(txn))
	}
	return report{
		Journal: journalPath, Final: finalPath,
		FinalReadVersion: state.ReadVersion, HotKeys: len(state.Keys), HotKeysWritten: written,
		Attempts: len(history), Markers: len(state.Markers), CommittedAttempts: res.CommittedAttempts,
		UnknownApplied:         names(res.UnknownApplied),
		UnknownNotApplied:      names(res.UnknownNotApplied),
		CommittedWithoutMarker: names(res.CommittedWithoutMarker),
		RejectedWithMarker:     names(res.RejectedWithMarker),
		OrphanMarkers:          names(res.OrphanMarkers),
		UnmarkedFinalValues:    unmarked,
		DoubleApplied:          double,
		UnknownUnresolved:      names(res.UnknownUnresolved),
		UnrecognizedOutcome:    names(res.UnrecognizedOutcome),
		MaxAttemptReadVersion:  res.MaxAttemptReadVersion,
		Consistent:             res.Consistent(),
		Conclusive:             res.Conclusive(),
	}
}

func names(refs []domain.AttemptRef) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.String())
	}
	return out
}

func printReport(r *report) {
	fmt.Printf("%s\n  attempts %d, committed %d, markers %d\n  unknown applied %d, unknown not applied %d, unknown unresolved %d\n  committed without marker %d, rejected with marker %d, orphan markers %d, unrecognized outcome %d\n  hot keys %d (written %d, not written by an applied attempt %d), final read version %d (max attempt read version %d, need a gap over %d)\n  logical txns applied twice %d\n  consistent %t, conclusive %t\n",
		r.Journal, r.Attempts, r.CommittedAttempts, r.Markers,
		len(r.UnknownApplied), len(r.UnknownNotApplied), len(r.UnknownUnresolved),
		len(r.CommittedWithoutMarker), len(r.RejectedWithMarker), len(r.OrphanMarkers), len(r.UnrecognizedOutcome),
		r.HotKeys, r.HotKeysWritten, len(r.UnmarkedFinalValues),
		r.FinalReadVersion, r.MaxAttemptReadVersion, domain.MaxTxnLifeVersions,
		len(r.DoubleApplied), r.Consistent, r.Conclusive)
}

func writeReport(path string, r *report) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write report %q: %w", path, err)
	}
	return nil
}
