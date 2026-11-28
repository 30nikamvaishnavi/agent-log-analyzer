package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-log-analyzer/internal/generator"
	"agent-log-analyzer/internal/report"
)

func TestCLIGenAnalyzeEvaluateFlow(t *testing.T) {
	dir := t.TempDir()
	samplePath := filepath.Join(dir, "sample.jsonl")
	gtPath := filepath.Join(dir, "ground_truth.json")
	jsonReportPath := filepath.Join(dir, "report.json")
	mdReportPath := filepath.Join(dir, "report.md")

	var stdout, stderr bytes.Buffer

	// 1. gen
	if err := run([]string{"gen", "--runs", "30", "--seed", "42", "--output", samplePath}, &stdout, &stderr); err != nil {
		t.Fatalf("gen command failed: %v (stderr: %s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Generated 30 synthetic runs") {
		t.Fatalf("unexpected gen output: %s", stdout.String())
	}

	// 2. analyze -> JSON file
	stdout.Reset()
	if err := run([]string{"analyze", "--input", samplePath, "--format", "json", "--output", jsonReportPath}, &stdout, &stderr); err != nil {
		t.Fatalf("analyze json failed: %v", err)
	}

	// 3. analyze -> Markdown file
	if err := run([]string{"analyze", "--input", samplePath, "--format", "markdown", "--output", mdReportPath}, &stdout, &stderr); err != nil {
		t.Fatalf("analyze markdown failed: %v", err)
	}

	// 4. analyze -> Table verbose stdout
	stdout.Reset()
	if err := run([]string{"analyze", "--input", samplePath, "--format", "table", "--verbose"}, &stdout, &stderr); err != nil {
		t.Fatalf("analyze table verbose failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "RUN EXECUTION TIMELINES") {
		t.Fatalf("expected verbose terminal timeline output")
	}

	// 5. evaluate -> JSON stdout
	stdout.Reset()
	if err := run([]string{"evaluate", "--input", samplePath, "--ground-truth", gtPath, "--format", "json"}, &stdout, &stderr); err != nil {
		t.Fatalf("evaluate command failed: %v", err)
	}

	var eval generator.EvaluationReport
	if err := json.Unmarshal(stdout.Bytes(), &eval); err != nil {
		t.Fatalf("decode evaluate json: %v", err)
	}
	if eval.TotalGroundTruth == 0 || eval.Overall.TP == 0 {
		t.Fatalf("unexpected empty evaluation: %+v", eval)
	}

	// 6. help & subcommand help
	stdout.Reset()
	if err := run([]string{"help"}, &stdout, &stderr); err != nil {
		t.Fatalf("help command failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "USAGE:") {
		t.Fatalf("help output missing USAGE: %s", stdout.String())
	}
	stdout.Reset()
	if err := run([]string{"help", "analyze"}, &stdout, &stderr); err != nil {
		t.Fatalf("help analyze failed: %v", err)
	}
}

func TestCLIMultiFileAndErrorCases(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "part1.jsonl")
	f2 := filepath.Join(dir, "part2.jsonl")

	if err := os.WriteFile(f1, []byte(`{"run_id":"r1","step":1,"tool":"search","output":"ok","latency_ms":20,"status":"ok"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte(`{"run_id":"r2","step":1,"tool":"db","error":"timeout","latency_ms":6000,"status":"timeout"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := run([]string{"analyze", "--input", f1, "--input", f2, "--format", "json"}, &stdout, &stderr); err != nil {
		t.Fatalf("multi-file analyze failed: %v", err)
	}
	var rep report.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("decode multi-file report: %v", err)
	}
	if rep.TotalRuns != 2 || rep.TotalSteps != 2 {
		t.Fatalf("got runs=%d steps=%d, want 2 and 2", rep.TotalRuns, rep.TotalSteps)
	}

	// Unknown command & invalid format errors
	if err := run([]string{"unknown-cmd"}, &stdout, &stderr); err == nil {
		t.Error("expected error for unknown command")
	}
	if err := run([]string{"analyze"}, &stdout, &stderr); err == nil {
		t.Error("expected error when --input is omitted")
	}
	if err := run([]string{"analyze", "--input", f1, "--format", "xml"}, &stdout, &stderr); err == nil {
		t.Error("expected error for unsupported format")
	}
}

func TestServeHTTPHandlers(t *testing.T) {
	dir := t.TempDir()
	samplePath := filepath.Join(dir, "sample.jsonl")
	gtPath := filepath.Join(dir, "ground_truth.json")
	webDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>ok</html>"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := run([]string{"gen", "--runs", "10", "--seed", "7", "--output", samplePath, "--ground-truth", gtPath}, &stdout, &stderr); err != nil {
		t.Fatalf("gen failed: %v", err)
	}

	handler := newServeHandler(webDir, samplePath, gtPath, 5000)

	// GET /api/sample-data
	req := httptest.NewRequest(http.MethodGet, "/api/sample-data", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/sample-data status = %d", rec.Code)
	}
	var sampleResp struct {
		Report     report.Report              `json:"report"`
		Evaluation generator.EvaluationReport `json:"evaluation"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sampleResp); err != nil {
		t.Fatalf("decode sample-data: %v", err)
	}
	if sampleResp.Report.TotalRuns != 10 || sampleResp.Evaluation.TotalGroundTruth == 0 {
		t.Fatalf("unexpected sample-data response: %+v", sampleResp)
	}

	// POST /api/analyze
	body := `{"jsonl":"{\"run_id\":\"web-1\",\"step\":1,\"tool\":\"db\",\"error\":\"timeout\",\"latency_ms\":6000,\"status\":\"timeout\"}"}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/analyze", strings.NewReader(body))
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("POST /api/analyze status = %d", rec2.Code)
	}
	var analyzeResp struct {
		Report report.Report `json:"report"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &analyzeResp); err != nil {
		t.Fatalf("decode analyze response: %v", err)
	}
	if analyzeResp.Report.TotalFailures != 2 {
		t.Fatalf("expected 2 failures (tool_timeout + premature_stop), got %d", analyzeResp.Report.TotalFailures)
	}
}
