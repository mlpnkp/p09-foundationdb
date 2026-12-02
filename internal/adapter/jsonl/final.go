package jsonl

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

var ErrBadFinalLine = errors.New("bad final state line")

const (
	lineMeta   = "meta"
	lineKey    = "key"
	lineMarker = "marker"
)

type finalLine struct {
	Type        string `json:"type"`
	ReadVersion int64  `json:"read_version,omitzero"`
	Key         string `json:"k,omitempty"`
	Value       string `json:"v,omitempty"`
	Marker      string `json:"m,omitempty"`
}

func WriteFinal(w io.Writer, s domain.FinalState) error {
	buf := bufio.NewWriter(w)
	enc := json.NewEncoder(buf)
	if err := enc.Encode(finalLine{Type: lineMeta, ReadVersion: s.ReadVersion}); err != nil {
		return fmt.Errorf("encode final meta: %w", err)
	}
	for _, o := range s.Keys {
		if err := enc.Encode(finalLine{Type: lineKey, Key: string(o.Key), Value: string(o.Value)}); err != nil {
			return fmt.Errorf("encode final key %q: %w", o.Key, err)
		}
	}
	for _, m := range s.Markers {
		if err := enc.Encode(finalLine{Type: lineMarker, Marker: m.String()}); err != nil {
			return fmt.Errorf("encode marker %s: %w", m, err)
		}
	}
	if err := buf.Flush(); err != nil {
		return fmt.Errorf("flush final state: %w", err)
	}
	return nil
}

type finalReader struct {
	state   domain.FinalState
	hasMeta bool
	keys    map[domain.Key]bool
	markers map[domain.AttemptRef]bool
}

func ReadFinal(r io.Reader) (domain.FinalState, error) {
	fr := finalReader{keys: make(map[domain.Key]bool), markers: make(map[domain.AttemptRef]bool)}
	dec := json.NewDecoder(r)
	for n := 1; dec.More(); n++ {
		var line finalLine
		if err := dec.Decode(&line); err != nil {
			return domain.FinalState{}, fmt.Errorf("decode final line %d: %w", n, err)
		}
		if err := fr.apply(&line); err != nil {
			return domain.FinalState{}, fmt.Errorf("final line %d: %w", n, err)
		}
	}
	if !fr.hasMeta {
		return domain.FinalState{}, fmt.Errorf("no meta line: %w", ErrBadFinalLine)
	}
	return fr.state, nil
}

func (fr *finalReader) apply(l *finalLine) error {
	switch l.Type {
	case lineMeta:
		if fr.hasMeta {
			return fmt.Errorf("second meta line: %w", ErrBadFinalLine)
		}
		fr.hasMeta = true
		fr.state.ReadVersion = l.ReadVersion
	case lineKey:
		k := domain.Key(l.Key)
		if fr.keys[k] {
			return fmt.Errorf("key %q repeated: %w", k, ErrBadFinalLine)
		}
		fr.keys[k] = true
		fr.state.Keys = append(fr.state.Keys, domain.Observation{Key: k, Value: domain.Value(l.Value)})
	case lineMarker:
		ref, err := domain.ParseAttemptRef(l.Marker)
		if err != nil {
			return fmt.Errorf("marker %q: %w", l.Marker, errors.Join(ErrBadFinalLine, err))
		}
		if fr.markers[ref] {
			return fmt.Errorf("marker %s repeated: %w", ref, ErrBadFinalLine)
		}
		fr.markers[ref] = true
		fr.state.Markers = append(fr.state.Markers, ref)
	default:
		return fmt.Errorf("type %q: %w", l.Type, ErrBadFinalLine)
	}
	return nil
}
