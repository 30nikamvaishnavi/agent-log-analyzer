package report_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/classifier/rules"
	"agent-log-analyzer/internal/parser"
	"agent-log-analyzer/internal/report"
)

func TestReportExporters(t *testing.T) {
	jsonl := `{"run_id":"run-01","step":1,"tool":"weather_lookup","input":{"city":"Seattle","unit":"celsius"},"output":{"temp":14,"unit":"fahrenheit"},"latency_ms":120,"status":"ok"}
{"run_id":"run-01","step":2,"tool":"final_answer","output":"Seattle is 14 degrees.","latency_ms":15,"status":"final"}
{"run_id":"run-02","step":1,"tool":"db_query","input":{"sql":"SELECT 1"},"error":"request timed out","latency_ms":6200,"status":"timeout"}
`

	parseRes, err := parser.ParseReader(strings.NewReader(jsonl), "sample.jsonl", parser.DefaultOptions())
	if err != nil {
		t.Fatalf("ParseReader failed: %v", err)
	}

	engine := classifier.NewEngine(classifier.DefaultRuleContext(), rules.DefaultRules()...)
	rep := report.Build([]string{"sample.jsonl"}, parseRes, engine)

	if rep.TotalRuns != 2 {
		t.Errorf("TotalRuns = %d, want 2", rep.TotalRuns)
	}
	if rep.TotalSteps != 3 {
		t.Errorf("TotalSteps = %d, want 3", rep.TotalSteps)
	}
	if rep.TotalFailures != 3 {
		t.Errorf("TotalFailures = %d, want 3 (unit_mismatch, tool_timeout, premature_stop)", rep.TotalFailures)
	}
	if rep.FailingRuns != 2 {
		t.Errorf("FailingRuns = %d, want 2", rep.FailingRuns)
	}

	// Test JSON export round-trip
	var jsonBuf bytes.Buffer
	if err := report.WriteJSON(&jsonBuf, rep); err != nil {
		t.Fatalf("WriteJSON failed: %v", err)
	}
	var decoded report.Report
	if err := json.Unmarshal(jsonBuf.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal exported JSON failed: %v", err)
	}
	if decoded.TotalFailures != rep.TotalFailures || len(decoded.RunTimelines) != 2 {
		t.Errorf("decoded JSON report mismatch: %+v", decoded)
	}

	// Test Markdown export
	var mdBuf bytes.Buffer
	if err := report.WriteMarkdown(&mdBuf, rep); err != nil {
		t.Fatalf("WriteMarkdown failed: %v", err)
	}
	md := mdBuf.String()
	for _, want := range []string{
		"# Agent Log Analysis Report",
		"## Summary",
		"## Failures by Type",
		"## Failures by Tool",
		"## Top Failing Runs",
		"## Run Execution Timelines",
		"unit_mismatch",
		"tool_timeout",
		"premature_stop",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown output missing expected section/text %q", want)
		}
	}

	// Test Terminal export (verbose)
	var termBuf bytes.Buffer
	if err := report.WriteTerminal(&termBuf, rep, true); err != nil {
		t.Fatalf("WriteTerminal failed: %v", err)
	}
	term := termBuf.String()
	for _, want := range []string{
		"AGENT LOG ANALYZER REPORT",
		"FAILURES BY TYPE",
		"FAILURES BY TOOL",
		"TOP FAILING RUNS",
		"RUN EXECUTION TIMELINES",
	} {
		if !strings.Contains(term, want) {
			t.Errorf("Terminal output missing expected section %q", want)
		}
	}
}
