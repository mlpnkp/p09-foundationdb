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
	lines := make([]finalLine, 0, 1+len(s.Keys)+len(s.Markers))
	lines = append(lines, finalLine{Type: lineMeta, ReadVersion: s.ReadVersion})
	for _, o := range s.Keys {
		lines = append(lines, finalLine{Type: lineKey, Key: string(o.Key), Value: string(o.Value)})
	}
	for _, m := range s.Markers {
		lines = append(lines, finalLine{Type: lineMarker, Marker: m.String()})
	}
	for i := range lines {
		if err := enc.Encode(&lines[i]); err != nil {
			return fmt.Errorf("encode final line %d: %w", i+1, err)
		}
	}
	if err := buf.Flush(); err != nil {
		return fmt.Errorf("flush final state: %w", err)
	}
	return nil
}

func ReadFinal(r io.Reader) (domain.FinalState, error) {
	var s domain.FinalState
	dec := json.NewDecoder(r)
	for n := 1; dec.More(); n++ {
		var line finalLine
		if err := dec.Decode(&line); err != nil {
			return domain.FinalState{}, fmt.Errorf("decode final line %d: %w", n, err)
		}
		if err := line.applyTo(&s, n); err != nil {
			return domain.FinalState{}, err
		}
	}
	return s, nil
}

func (l *finalLine) applyTo(s *domain.FinalState, n int) error {
	switch l.Type {
	case lineMeta:
		s.ReadVersion = l.ReadVersion
	case lineKey:
		s.Keys = append(s.Keys, domain.Observation{Key: domain.Key(l.Key), Value: domain.Value(l.Value)})
	case lineMarker:
		ref, err := domain.ParseAttemptRef(l.Marker)
		if err != nil {
			return fmt.Errorf("final line %d: %w", n, err)
		}
		s.Markers = append(s.Markers, ref)
	default:
		return fmt.Errorf("final line %d type %q: %w", n, l.Type, ErrBadFinalLine)
	}
	return nil
}
