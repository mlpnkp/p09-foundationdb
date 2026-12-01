package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mlpnkp/p09-foundationdb/internal/app"
	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

type fakeFinalReader struct {
	calledAt time.Time
	hotKeys  int
}

func (r *fakeFinalReader) ReadFinal(_ context.Context, w domain.Workload) (domain.FinalState, error) {
	r.calledAt = time.Now()
	r.hotKeys = w.HotKeys()
	return domain.FinalState{ReadVersion: 7}, nil
}

func TestCaptureFinal_WaitsSettleBeforeReading(t *testing.T) {
	w, err := domain.NewWorkload(10, 2)
	if err != nil {
		t.Fatal(err)
	}
	reader := &fakeFinalReader{}
	start := time.Now()

	got, err := app.CaptureFinal(t.Context(), 30*time.Millisecond, reader, w)

	if err != nil {
		t.Fatal(err)
	}
	if waited := reader.calledAt.Sub(start); waited < 30*time.Millisecond {
		t.Fatalf("read after %v, want at least the 30ms settle", waited)
	}
	if got.ReadVersion != 7 || reader.hotKeys != 10 {
		t.Fatalf("CaptureFinal = %+v, reader saw %d hot keys", got, reader.hotKeys)
	}
}

func TestCaptureFinal_StopsWhenContextEnds(t *testing.T) {
	w, err := domain.NewWorkload(10, 2)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	reader := &fakeFinalReader{}

	_, err = app.CaptureFinal(ctx, time.Hour, reader, w)

	if !errors.Is(err, context.Canceled) || !reader.calledAt.IsZero() {
		t.Fatalf("CaptureFinal error = %v, reader called = %v; want canceled without reading", err, !reader.calledAt.IsZero())
	}
}
