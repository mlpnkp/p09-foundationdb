package app

import (
	"context"
	"fmt"
	"time"

	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

type FinalReader interface {
	ReadFinal(ctx context.Context, w domain.Workload) (domain.FinalState, error)
}

func CaptureFinal(ctx context.Context, settle time.Duration, reader FinalReader, w domain.Workload) (domain.FinalState, error) {
	timer := time.NewTimer(settle)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return domain.FinalState{}, fmt.Errorf("settle %s before final read: %w", settle, ctx.Err())
	case <-timer.C:
	}
	state, err := reader.ReadFinal(ctx, w)
	if err != nil {
		return domain.FinalState{}, fmt.Errorf("final read of %d hot keys: %w", w.HotKeys(), err)
	}
	return state, nil
}
