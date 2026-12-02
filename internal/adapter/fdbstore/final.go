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
	markerSpace      = "m/"
	markerPageLimit  = 10000
	finalReadTimeout = 30 * time.Second
	timeoutPause     = 500 * time.Millisecond
)

func (s *Store) markerKey(ref domain.AttemptRef) fdb.Key {
	return s.key(domain.Key(markerSpace + ref.String()))
}

func (s *Store) ReadFinal(ctx context.Context, w domain.Workload) (domain.FinalState, error) {
	keys := make([]domain.Key, 0, w.HotKeys())
	for i := range w.HotKeys() {
		keys = append(keys, w.Key(i))
	}
	var state domain.FinalState
	err := s.readTransact(ctx, func(tr fdb.Transaction) error {
		var err error
		if state.ReadVersion, err = tr.GetReadVersion().Get(); err != nil {
			return err
		}
		state.Keys, err = s.read(tr, keys)
		return err
	})
	if err != nil {
		return domain.FinalState{}, fmt.Errorf("read %d hot keys: %w", len(keys), err)
	}
	if state.Markers, err = s.readMarkers(ctx); err != nil {
		return domain.FinalState{}, err
	}
	return state, nil
}

func (s *Store) readMarkers(ctx context.Context) ([]domain.AttemptRef, error) {
	space := s.prefix + markerSpace
	whole, err := fdb.PrefixRange([]byte(space))
	if err != nil {
		return nil, fmt.Errorf("range of markers %q: %w", space, err)
	}
	begin := fdb.Key(space)
	var markers []domain.AttemptRef
	for {
		var page []fdb.KeyValue
		err := s.readTransact(ctx, func(tr fdb.Transaction) error {
			var err error
			r := fdb.KeyRange{Begin: begin, End: whole.End}
			page, err = tr.GetRange(r, fdb.RangeOptions{Limit: markerPageLimit}).GetSliceWithError()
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
		begin = append(append(fdb.Key(nil), page[len(page)-1].Key...), 0)
	}
}

func (s *Store) readTransact(ctx context.Context, read func(fdb.Transaction) error) error {
	for {
		_, err := s.db.Transact(func(tr fdb.Transaction) (any, error) {
			if err := tr.Options().SetTimeout(finalReadTimeout.Milliseconds()); err != nil {
				return nil, err
			}
			return nil, read(tr)
		})
		if !timedOut(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(timeoutPause):
		}
	}
}
