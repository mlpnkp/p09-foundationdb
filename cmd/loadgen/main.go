package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mlpnkp/p09-foundationdb/internal/adapter/fdbstore"
	"github.com/mlpnkp/p09-foundationdb/internal/adapter/jsonl"
	"github.com/mlpnkp/p09-foundationdb/internal/app"
	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

type options struct {
	clusterFile string
	out         string
	prefix      string
	clients     int
	hotKeys     int
	keysPerTxn  int
	duration    time.Duration
	timeout     time.Duration
	seed        uint64
	snapshot    bool
	final       string
	settle      time.Duration
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "loadgen:", err)
		os.Exit(1)
	}
}

func parse() options {
	var o options
	flag.StringVar(&o.clusterFile, "cluster-file", "/etc/foundationdb/fdb.cluster", "FoundationDB cluster file")
	flag.StringVar(&o.out, "out", "journal.jsonl", "journal of attempts, JSONL")
	flag.StringVar(&o.prefix, "prefix", "p09/", "key prefix, cleared before the run")
	flag.IntVar(&o.clients, "clients", 8, "concurrent clients")
	flag.IntVar(&o.hotKeys, "hot", 1000, "hot set size: fewer keys, more conflicts")
	flag.IntVar(&o.keysPerTxn, "keys", 4, "keys read and written by every transaction")
	flag.DurationVar(&o.duration, "duration", 30*time.Second, "run length")
	flag.DurationVar(&o.timeout, "timeout", 5*time.Second, "timeout of one attempt")
	flag.Uint64Var(&o.seed, "seed", 1, "seed of the key choice")
	flag.BoolVar(&o.snapshot, "snapshot", false, "read through snapshot: no read conflicts, may expose non-serializable histories")
	flag.StringVar(&o.final, "final", "", "final state of hot keys and markers, JSONL (default: <out without .jsonl>.final.jsonl)")
	flag.DurationVar(&o.settle, "settle", 6*time.Second, "pause after the load before the final read; FDB rejects commits older than 5s")
	flag.Parse()
	if o.final == "" {
		o.final = strings.TrimSuffix(o.out, ".jsonl") + ".final.jsonl"
	}
	return o
}

func run() error {
	o := parse()
	workload, err := domain.NewWorkload(o.hotKeys, o.keysPerTxn)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := fdbstore.Open(o.clusterFile, o.prefix, o.timeout)
	if err != nil {
		return err
	}
	defer store.Close()

	clearCtx, cancelClear := context.WithTimeout(ctx, 30*time.Second)
	defer cancelClear()
	if err := store.Clear(clearCtx); err != nil {
		return err
	}

	if err := os.Remove(o.final); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale final state %q: %w", o.final, err)
	}
	file, err := os.Create(o.out)
	if err != nil {
		return fmt.Errorf("create journal %q: %w", o.out, err)
	}
	journal := jsonl.NewWriter(file)

	runCtx, cancelRun := context.WithTimeout(ctx, o.duration)
	defer cancelRun()
	cfg := app.LoadConfig{Clients: o.clients, Seed: o.seed, Workload: workload, Snapshot: o.snapshot}
	runErr := app.RunLoad(runCtx, cfg, store, journal)
	if err := errors.Join(runErr, journal.Flush(), file.Close()); err != nil {
		return err
	}
	if err := captureFinal(ctx, o, store, workload); err != nil {
		fmt.Fprintln(os.Stderr, "loadgen: final state not written, the journal is complete:", err)
	}
	return nil
}

func captureFinal(ctx context.Context, o options, store *fdbstore.Store, workload domain.Workload) error {
	finalCtx, cancel := context.WithTimeout(ctx, o.settle+2*time.Minute)
	defer cancel()
	state, err := app.CaptureFinal(finalCtx, o.settle, store, workload)
	if err != nil {
		return err
	}
	return jsonl.WriteFinalFile(o.final, state)
}
