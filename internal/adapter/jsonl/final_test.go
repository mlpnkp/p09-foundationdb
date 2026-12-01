package jsonl_test

import (
	"bytes"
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
		Markers: []domain.AttemptRef{{Txn: "c2-7", Number: 1}, {Txn: "c0-3", Number: 2}},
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

func TestFinalState_RejectsUnknownLineType(t *testing.T) {
	_, err := jsonl.ReadFinal(strings.NewReader(`{"type":"meta","read_version":1}` + "\n" + `{"type":"bogus"}` + "\n"))
	if err == nil {
		t.Fatal("ReadFinal accepted an unknown line type")
	}
}
