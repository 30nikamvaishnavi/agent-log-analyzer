package model_test

import (
	"encoding/json"
	"testing"

	"agent-log-analyzer/internal/model"
)

func TestLogEntryValidate(t *testing.T) {
	tests := []struct {
		name    string
		entry   model.LogEntry
		wantErr bool
	}{
		{
			name:    "valid tool step",
			entry:   model.LogEntry{RunID: "r1", Step: 1, Tool: "search", LatencyMS: 20, Status: "ok"},
			wantErr: false,
		},
		{
			name:    "valid final step without explicit tool",
			entry:   model.LogEntry{RunID: "r1", Step: 2, LatencyMS: 5, Status: "final"},
			wantErr: false,
		},
		{
			name:    "missing run_id",
			entry:   model.LogEntry{Step: 1, Tool: "search", LatencyMS: 10, Status: "ok"},
			wantErr: true,
		},
		{
			name:    "negative step",
			entry:   model.LogEntry{RunID: "r1", Step: -1, Tool: "search", LatencyMS: 10, Status: "ok"},
			wantErr: true,
		},
		{
			name:    "negative latency",
			entry:   model.LogEntry{RunID: "r1", Step: 1, Tool: "search", LatencyMS: -2, Status: "ok"},
			wantErr: true,
		},
		{
			name:    "missing status",
			entry:   model.LogEntry{RunID: "r1", Step: 1, Tool: "search", LatencyMS: 10},
			wantErr: true,
		},
		{
			name:    "missing tool on non-final step",
			entry:   model.LogEntry{RunID: "r1", Step: 1, LatencyMS: 10, Status: "ok"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.entry.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestCanonicalJSONAndExtractText(t *testing.T) {
	a := json.RawMessage(`{"b": 2, "a": [1, {"y": true, "x": null}]}`)
	b := json.RawMessage(`{"a":[1,{"x":null,"y":true}],"b":2}`)

	if model.CanonicalJSON(a) != model.CanonicalJSON(b) {
		t.Fatalf("CanonicalJSON mismatch:\n%s\nvs\n%s", model.CanonicalJSON(a), model.CanonicalJSON(b))
	}

	if got := model.ExtractText(json.RawMessage(`"hello world"`)); got != "hello world" {
		t.Errorf("ExtractText string = %q, want %q", got, "hello world")
	}
	if got := model.ExtractText(json.RawMessage(`null`)); got != "" {
		t.Errorf("ExtractText null = %q, want empty", got)
	}
}
