package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseReader(t *testing.T) {
	tests := []struct {
		name           string
		input          string
		opts           Options
		wantRuns       int
		wantSteps      int
		wantErrors     int
		wantErrLine    int
		wantFirstRunID string
	}{
		{
			name:       "empty input",
			input:      "",
			opts:       DefaultOptions(),
			wantRuns:   0,
			wantSteps:  0,
			wantErrors: 0,
		},
		{
			name:       "whitespace only",
			input:      "\n   \n\t\n",
			opts:       DefaultOptions(),
			wantRuns:   0,
			wantSteps:  0,
			wantErrors: 0,
		},
		{
			name: "valid single run multiple steps unordered steps",
			input: `{"run_id":"run-1","step":2,"tool":"final_answer","input":"done","output":"42","latency_ms":12,"status":"final"}
{"run_id":"run-1","step":1,"tool":"calculator","input":{"expr":"6*7"},"output":{"result":42},"latency_ms":25,"status":"ok"}
`,
			opts:           DefaultOptions(),
			wantRuns:       1,
			wantSteps:      2,
			wantErrors:     0,
			wantFirstRunID: "run-1",
		},
		{
			name: "malformed JSON line captures exact line number and continues",
			input: `{"run_id":"run-a","step":1,"tool":"search","input":{"q":"go"},"output":"ok","latency_ms":15,"status":"ok"}
{broken json line
{"run_id":"run-a","step":2,"tool":"final_answer","output":"done","latency_ms":5,"status":"final"}
`,
			opts:        DefaultOptions(),
			wantRuns:    1,
			wantSteps:   2,
			wantErrors:  1,
			wantErrLine: 2,
		},
		{
			name: "validation error missing run_id and negative latency",
			input: `{"step":1,"tool":"search","latency_ms":10,"status":"ok"}
{"run_id":"run-b","step":1,"tool":"search","latency_ms":-5,"status":"ok"}
{"run_id":"run-b","step":2,"tool":"final_answer","output":"ok","latency_ms":4,"status":"final"}
`,
			opts:        DefaultOptions(),
			wantRuns:    1,
			wantSteps:   1,
			wantErrors:  2,
			wantErrLine: 1,
		},
		{
			name: "large line exceeding 64KB default bufio scanner token limit",
			input: fmt.Sprintf(
				`{"run_id":"run-large","step":1,"tool":"doc_fetch","input":{"id":1},"output":"%s","latency_ms":40,"status":"ok"}`+"\n",
				strings.Repeat("x", 128*1024),
			),
			opts: Options{
				InitialBufferSize: 16 * 1024,
				MaxTokenSize:      512 * 1024,
			},
			wantRuns:       1,
			wantSteps:      1,
			wantErrors:     0,
			wantFirstRunID: "run-large",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := ParseReader(strings.NewReader(tc.input), "test.jsonl", tc.opts)
			if err != nil {
				t.Fatalf("unexpected fatal error: %v", err)
			}
			if len(res.Runs) != tc.wantRuns {
				t.Errorf("got %d runs, want %d", len(res.Runs), tc.wantRuns)
			}
			if res.TotalSteps != tc.wantSteps {
				t.Errorf("got %d steps, want %d", res.TotalSteps, tc.wantSteps)
			}
			if len(res.Errors) != tc.wantErrors {
				t.Errorf("got %d parse errors, want %d (%v)", len(res.Errors), tc.wantErrors, res.Errors)
			}
			if tc.wantErrLine > 0 && len(res.Errors) > 0 && res.Errors[0].Line != tc.wantErrLine {
				t.Errorf("got first error line %d, want %d", res.Errors[0].Line, tc.wantErrLine)
			}
			if tc.wantFirstRunID != "" && len(res.Runs) > 0 && res.Runs[0].RunID != tc.wantFirstRunID {
				t.Errorf("got first run_id %q, want %q", res.Runs[0].RunID, tc.wantFirstRunID)
			}
			if tc.name == "valid single run multiple steps unordered steps" && len(res.Runs) == 1 {
				if res.Runs[0].Steps[0].Step != 1 || res.Runs[0].Steps[1].Step != 2 {
					t.Errorf("steps were not sorted by step number: %+v", res.Runs[0].Steps)
				}
			}
		})
	}
}

func TestParseFilesConcurrent(t *testing.T) {
	dir := t.TempDir()
	var paths []string

	for i := 0; i < 6; i++ {
		p := filepath.Join(dir, fmt.Sprintf("part_%d.jsonl", i))
		var sb strings.Builder
		for r := 0; r < 10; r++ {
			runID := fmt.Sprintf("run-%02d-%02d", i, r)
			sb.WriteString(fmt.Sprintf(`{"run_id":%q,"step":1,"tool":"weather_lookup","input":{"city":"NYC"},"output":{"temp":21,"unit":"celsius"},"latency_ms":42,"status":"ok"}`+"\n", runID))
			sb.WriteString(fmt.Sprintf(`{"run_id":%q,"step":2,"tool":"final_answer","output":"It is 21 C.","latency_ms":8,"status":"final"}`+"\n", runID))
		}
		if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
			t.Fatalf("write temp file: %v", err)
		}
		paths = append(paths, p)
	}

	opts := DefaultOptions()
	opts.Concurrency = 4
	res, err := ParseFiles(paths, opts)
	if err != nil {
		t.Fatalf("ParseFiles failed: %v", err)
	}
	if len(res.Runs) != 60 {
		t.Fatalf("got %d runs, want 60", len(res.Runs))
	}
	if res.TotalSteps != 120 {
		t.Fatalf("got %d total steps, want 120", res.TotalSteps)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", res.Errors)
	}
}

func TestParseFilesMissingFile(t *testing.T) {
	_, err := ParseFiles([]string{"/nonexistent/path/missing.jsonl"}, DefaultOptions())
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestParseReaderLargeStream(t *testing.T) {
	const totalLines = 10000
	var sb strings.Builder
	for i := 0; i < totalLines; i++ {
		runIdx := i / 2
		stepNum := (i % 2) + 1
		if stepNum == 1 {
			sb.WriteString(fmt.Sprintf(`{"run_id":"stream-%05d","step":1,"tool":"lookup","input":{"id":%d},"output":{"val":%d},"latency_ms":12,"status":"ok"}`+"\n", runIdx, i, i*2))
		} else {
			sb.WriteString(fmt.Sprintf(`{"run_id":"stream-%05d","step":2,"tool":"final_answer","output":"val %d","latency_ms":4,"status":"final"}`+"\n", runIdx, (i-1)*2))
		}
	}

	opts := Options{
		InitialBufferSize: 4 * 1024,
		MaxTokenSize:      128 * 1024,
	}
	res, err := ParseReader(strings.NewReader(sb.String()), "large_stream.jsonl", opts)
	if err != nil {
		t.Fatalf("ParseReader large stream failed: %v", err)
	}
	if res.TotalSteps != totalLines {
		t.Fatalf("got %d steps, want %d", res.TotalSteps, totalLines)
	}
	if len(res.Runs) != totalLines/2 {
		t.Fatalf("got %d runs, want %d", len(res.Runs), totalLines/2)
	}
}

func BenchmarkParseReader(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 1000; i++ {
		sb.WriteString(fmt.Sprintf(`{"run_id":"run-%04d","step":1,"tool":"database_query","input":{"table":"orders","limit":10},"output":{"count":42},"latency_ms":35,"status":"ok"}`+"\n", i))
	}
	payload := sb.String()
	opts := DefaultOptions()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := ParseReader(strings.NewReader(payload), "bench.jsonl", opts)
		if err != nil {
			b.Fatalf("ParseReader failed: %v", err)
		}
		if res.TotalSteps != 1000 {
			b.Fatalf("unexpected step count: %d", res.TotalSteps)
		}
	}
}
