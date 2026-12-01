package fdbstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"

	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

const (
	markerSpace     = "m/"
	markerPageLimit = 10000
	readRetryPause  = 500 * time.Millisecond
)

func (s *Store) markerKey(ref domain.AttemptRef) fdb.Key {
	return fdb.Key(s.prefix + markerSpace + ref.String())
}

func (s *Store) ReadFinal(ctx context.Context, w domain.Workload) (domain.FinalState, error) {
	var state domain.FinalState
	err := s.retryRead(ctx, func() error {
		version, keys, err := s.readHotKeys(w)
		state.ReadVersion, state.Keys = version, keys
		return err
	})
	if err != nil {
		return domain.FinalState{}, fmt.Errorf("read hot keys: %w", err)
	}
	if state.Markers, err = s.readMarkers(ctx); err != nil {
		return domain.FinalState{}, err
	}
	return state, nil
}

func (s *Store) readHotKeys(w domain.Workload) (int64, []domain.Observation, error) {
	tr, err := s.newTxn()
	if err != nil {
		return 0, nil, err
	}
	defer tr.Cancel()
	version, err := tr.GetReadVersion().Get()
	if err != nil {
		return 0, nil, err
	}
	futures := make([]fdb.FutureByteSlice, 0, w.HotKeys())
	for i := range w.HotKeys() {
		futures = append(futures, tr.Get(s.key(w.Key(i))))
	}
	keys := make([]domain.Observation, 0, w.HotKeys())
	for i, f := range futures {
		v, err := f.Get()
		if err != nil {
			return 0, nil, err
		}
		keys = append(keys, domain.Observation{Key: w.Key(i), Value: domain.Value(v)})
	}
	return version, keys, nil
}

func (s *Store) readMarkers(ctx context.Context) ([]domain.AttemptRef, error) {
	space := s.prefix + markerSpace
	begin := fdb.Key(space)
	end := fdb.Key(space + "\xff")
	var markers []domain.AttemptRef
	for {
		var page []fdb.KeyValue
		err := s.retryRead(ctx, func() error {
			var err error
			page, err = s.readPage(begin, end)
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("read markers from %q: %w", begin, err)
		}
		for _, kv := range page {
			ref, err := domain.ParseAttemptRef(strings.TrimPrefix(string(kv.Key), space))
			if err != nil {
				return nil, err
			}
			markers = append(markers, ref)
		}
		if len(page) < markerPageLimit {
			return markers, nil
		}
		begin = append(fdb.Key(nil), page[len(page)-1].Key...)
		begin = append(begin, 0)
	}
}

func (s *Store) readPage(begin, end fdb.Key) ([]fdb.KeyValue, error) {
	tr, err := s.newTxn()
	if err != nil {
		return nil, err
	}
	defer tr.Cancel()
	r := fdb.KeyRange{Begin: begin, End: end}
	return tr.GetRange(r, fdb.RangeOptions{Limit: markerPageLimit}).GetSliceWithError()
}

func (s *Store) retryRead(ctx context.Context, read func() error) error {
	for {
		err := read()
		if err == nil {
			return nil
		}
		fe, ok := errors.AsType[fdb.Error](err)
		if !ok {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("last fdb error %d: %w", fe.Code, errors.Join(err, ctx.Err()))
		case <-time.After(readRetryPause):
		}
	}
}
