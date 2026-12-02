package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/mlpnkp/p09-foundationdb/internal/adapter/jsonl"
	"github.com/mlpnkp/p09-foundationdb/internal/app"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "summary:", err)
		os.Exit(1)
	}
}

func run() error {
	flag.Parse()
	for _, path := range flag.Args() {
		history, err := jsonl.ReadAllFile(path)
		if err != nil {
			return err
		}
		s := app.Summarize(history)
		fmt.Printf("%s\n  txns %d, committed %d, attempts %d\n  conflicts %d (%.1f%% of attempts), unknown %d, aborted %d\n  retried txns %d (%.1f%% of committed), retries per txn %.3f\n  throughput %.1f txn/s, average concurrency %.2f\n  latency p50 %v, p95 %v, p99 %v\n",
			path, s.Txns, s.Committed, s.Attempts,
			s.Conflicts, 100*s.ConflictRate, s.Unknown, s.Aborted,
			s.RetriedTxns, 100*s.RetriedRate, s.RetriesPerTxn,
			s.Throughput, s.AvgConcurrency,
			s.P50, s.P95, s.P99)
	}
	return nil
}
