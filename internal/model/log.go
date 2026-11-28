package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Common step statuses emitted in agent execution JSONL logs.
const (
	StatusOK      = "ok"
	StatusError   = "error"
	StatusTimeout = "timeout"
	StatusFinal   = "final"
)

// FinalAnswerTool is the canonical tool name representing a terminal agent response.
const FinalAnswerTool = "final_answer"

// LogEntry represents a single execution step in a JSONL agent log file.
type LogEntry struct {
	RunID      string          `json:"run_id"`
	Step       int             `json:"step"`
	Tool       string          `json:"tool"`
	Input      json.RawMessage `json:"input,omitempty"`
	Output     json.RawMessage `json:"output,omitempty"`
	Error      string          `json:"error,omitempty"`
	LatencyMS  int64           `json:"latency_ms"`
	Status     string          `json:"status"`
	Synthetic  bool            `json:"synthetic,omitempty"`
	SourceFile string          `json:"-"`
	LineNumber int             `json:"-"`
}

// Run groups all execution steps sharing a RunID, ordered by Step.
type Run struct {
	RunID string     `json:"run_id"`
	Steps []LogEntry `json:"steps"`
}

// Validate checks required fields and invariants on a parsed LogEntry.
func (e *LogEntry) Validate() error {
	if strings.TrimSpace(e.RunID) == "" {
		return errors.New("missing required field: run_id")
	}
	if e.Step < 0 {
		return fmt.Errorf("invalid step %d: must be non-negative", e.Step)
	}
	if e.LatencyMS < 0 {
		return fmt.Errorf("invalid latency_ms %d: must be non-negative", e.LatencyMS)
	}
	status := strings.ToLower(strings.TrimSpace(e.Status))
	if status == "" {
		return errors.New("missing required field: status")
	}
	if strings.TrimSpace(e.Tool) == "" && status != StatusFinal {
		return errors.New("missing required field: tool")
	}
	return nil
}

// NormalizedStatus returns the trimmed lowercase status string.
func (e *LogEntry) NormalizedStatus() string {
	return strings.ToLower(strings.TrimSpace(e.Status))
}

// NormalizedTool returns the trimmed lowercase tool name.
func (e *LogEntry) NormalizedTool() string {
	return strings.ToLower(strings.TrimSpace(e.Tool))
}

// IsFinalAnswer reports whether this step represents the agent's final response.
func (e *LogEntry) IsFinalAnswer() bool {
	tool := e.NormalizedTool()
	status := e.NormalizedStatus()
	return tool == FinalAnswerTool || tool == "respond" || tool == "answer" || status == StatusFinal
}

// InputText extracts a human-readable string from Input.
func (e *LogEntry) InputText() string {
	return ExtractText(e.Input)
}

// OutputText extracts a human-readable string from Output.
func (e *LogEntry) OutputText() string {
	return ExtractText(e.Output)
}

// CanonicalInput returns a deterministic JSON representation of Input so that
// semantically identical objects with different key orders or whitespace compare equal.
func (e *LogEntry) CanonicalInput() string {
	return CanonicalJSON(e.Input)
}

// ExtractText converts raw JSON (string, object, array, number, bool) into readable text.
func ExtractText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return s
		}
	}
	return string(trimmed)
}

// CanonicalJSON produces a normalized compact representation for a JSON value.
func CanonicalJSON(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var val any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&val); err != nil {
		return string(trimmed)
	}
	var buf bytes.Buffer
	writeCanonical(&buf, val)
	return buf.String()
}

func writeCanonical(buf *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case json.Number:
		buf.WriteString(x.String())
	case string:
		b, _ := json.Marshal(x)
		buf.Write(b)
	case []any:
		buf.WriteByte('[')
		for i, elem := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeCanonical(buf, elem)
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			buf.Write(kb)
			buf.WriteByte(':')
			writeCanonical(buf, x[k])
		}
		buf.WriteByte('}')
	default:
		buf.WriteString(strconv.Quote(fmt.Sprintf("%v", x)))
	}
}
