package report_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/classifier/rules"
	"agent-log-analyzer/internal/generator"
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

func TestPricingAPIHTTP503EndToEnd(t *testing.T) {
	jsonl := `{"run_id":"synth-run-0002","step":1,"tool":"pricing_api","input":{"currency":"USD","sku":"SKU-209"},"error":"upstream HTTP 503 service unavailable","latency_ms":230,"status":"error","synthetic":true}
{"run_id":"synth-run-0002","step":2,"tool":"final_answer","output":"[SYNTHETIC] Pricing service returned an upstream error; please retry shortly.","latency_ms":12,"status":"final","synthetic":true}
`
	parseRes, err := parser.ParseReader(strings.NewReader(jsonl), "pricing.jsonl", parser.DefaultOptions())
	if err != nil {
		t.Fatalf("ParseReader failed: %v", err)
	}

	engine := classifier.NewEngine(classifier.DefaultRuleContext(), rules.DefaultRules()...)
	rep := report.Build([]string{"pricing.jsonl"}, parseRes, engine)

	if rep.TotalFailures != 1 {
		t.Fatalf("TotalFailures = %d, want 1 (%+v)", rep.TotalFailures, rep.AllFailures)
	}
	f := rep.AllFailures[0]
	if f.RunID != "synth-run-0002" || f.Step != 1 || f.Tool != "pricing_api" || f.Type != classifier.FailureToolError {
		t.Fatalf("unexpected failure: %+v", f)
	}

	// Confirm final_answer step (step 2) is NOT classified as tool_error
	if len(rep.RunTimelines) != 1 || len(rep.RunTimelines[0].Steps) != 2 {
		t.Fatalf("unexpected timeline: %+v", rep.RunTimelines)
	}
	step1 := rep.RunTimelines[0].Steps[0]
	step2 := rep.RunTimelines[0].Steps[1]
	if len(step1.Failures) != 1 || step1.Failures[0].Type != classifier.FailureToolError {
		t.Errorf("expected tool_error on step 1, got %+v", step1.Failures)
	}
	if step2.Tool != "final_answer" || len(step2.Failures) != 0 {
		t.Errorf("final_answer step should have 0 failures, got %+v", step2.Failures)
	}

	// Confirm JSON, Markdown, and Terminal outputs all contain the exact failure
	var jsonBuf, mdBuf, termBuf bytes.Buffer
	if err := report.WriteJSON(&jsonBuf, rep); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	if err := report.WriteMarkdown(&mdBuf, rep); err != nil {
		t.Fatalf("WriteMarkdown: %v", err)
	}
	if err := report.WriteTerminal(&termBuf, rep, true); err != nil {
		t.Fatalf("WriteTerminal: %v", err)
	}

	for name, content := range map[string]string{
		"json":     jsonBuf.String(),
		"markdown": mdBuf.String(),
		"terminal": termBuf.String(),
	} {
		for _, needle := range []string{"synth-run-0002", "pricing_api", "tool_error", "HTTP 503"} {
			if !strings.Contains(content, needle) {
				t.Errorf("%s output missing %q", name, needle)
			}
		}
	}

	// Confirm ground-truth evaluation counts this detection as TP=1, FP=0, FN=0
	gt := &generator.GroundTruthDataset{
		Synthetic: true,
		Failures: []generator.GroundTruthFailure{
			{RunID: "synth-run-0002", Step: 1, Tool: "pricing_api", Type: classifier.FailureToolError},
		},
	}
	eval := generator.Evaluate(rep.AllFailures, gt)
	if eval.Overall.TP != 1 || eval.Overall.FP != 0 || eval.Overall.FN != 0 || eval.Overall.Precision != 1.0 || eval.Overall.Recall != 1.0 || eval.Overall.MicroF1 != 1.0 {
		t.Fatalf("unexpected evaluation metrics: %+v", eval.Overall)
	}
}
