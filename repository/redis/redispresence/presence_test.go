package redispresence

import (
	"context"
	"testing"
)

func TestParseTimestamp(t *testing.T) {
	tests := []struct {
		name   string
		input  any
		want   int64
		wantOK bool
	}{
		{name: "int64", input: int64(1700000000), want: 1700000000, wantOK: true},
		{name: "string", input: "1700000001", want: 1700000001, wantOK: true},
		{name: "bytes", input: []byte("1700000002"), want: 1700000002, wantOK: true},
		{name: "invalid string", input: "not-a-number", want: 0, wantOK: false},
		{name: "unsupported type", input: 12.34, want: 0, wantOK: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseTimestamp(tc.input)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("parseTimestamp(%v) = (%d, %v), want (%d, %v)", tc.input, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestGetBatchEmptyKeys(t *testing.T) {
	var db DB
	got, err := db.GetBatch(context.Background(), nil)
	if err != nil {
		t.Fatalf("expected nil error on empty keys, got %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty map, got %v", got)
	}
}
