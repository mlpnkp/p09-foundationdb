package jsonl_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mlpnkp/p09-foundationdb/internal/adapter/jsonl"
	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

func TestFinalState_RoundTrip(t *testing.T) {
	want := domain.FinalState{
		ReadVersion: 42,
		Keys: []domain.Observation{
			{Key: "k0000000"},
			{Key: "k0000001", Value: "c2-7/1"},
		},
		Markers: []domain.AttemptRef{mustRef(t, "c2-7/1"), mustRef(t, "c0-3/2")},
	}
	var buf bytes.Buffer
	if err := jsonl.WriteFinal(&buf, want); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(buf.String(), "\n"); lines != 1+len(want.Keys)+len(want.Markers) {
		t.Fatalf("final state has %d lines, want one meta line, one per key and one per marker", lines)
	}

	got, err := jsonl.ReadFinal(&buf)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, want)
	}
}

func mustRef(t *testing.T, s string) domain.AttemptRef {
	t.Helper()
	r, err := domain.ParseAttemptRef(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestFinalState_RejectsMalformedFile(t *testing.T) {
	meta := `{"type":"meta","read_version":1}` + "\n"
	cases := map[string]string{
		"missing meta":     `{"type":"key","k":"k0000000"}` + "\n",
		"duplicate meta":   meta + meta,
		"duplicate key":    meta + `{"type":"key","k":"k0000000"}` + "\n" + `{"type":"key","k":"k0000000"}` + "\n",
		"duplicate marker": meta + `{"type":"marker","m":"c0-0/1"}` + "\n" + `{"type":"marker","m":"c0-0/1"}` + "\n",
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := jsonl.ReadFinal(strings.NewReader(input)); !errors.Is(err, jsonl.ErrBadFinalLine) {
				t.Fatalf("ReadFinal error = %v, want ErrBadFinalLine", err)
			}
		})
	}
}

func TestReadFinalFile_RoundTrip(t *testing.T) {
	want := domain.FinalState{ReadVersion: 3, Keys: []domain.Observation{{Key: "k0000000", Value: "c0-0/1"}}}
	path := filepath.Join(t.TempDir(), "final.jsonl")
	if err := jsonl.WriteFinalFile(path, want); err != nil {
		t.Fatal(err)
	}

	got, err := jsonl.ReadFinalFile(path)

	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ReadFinalFile = %+v, %v; want %+v", got, err, want)
	}
}

func TestWriteFinalFile_LeavesNoFileOnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "final.jsonl")

	if err := jsonl.WriteFinalFile(path, domain.FinalState{}); err == nil {
		t.Fatal("WriteFinalFile into a missing directory succeeded")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat after failed write: %v, want not exist", err)
	}
}

func TestFinalState_RejectsUnknownLineType(t *testing.T) {
	_, err := jsonl.ReadFinal(strings.NewReader(`{"type":"meta","read_version":1}` + "\n" + `{"type":"bogus"}` + "\n"))
	if err == nil {
		t.Fatal("ReadFinal accepted an unknown line type")
	}
}
