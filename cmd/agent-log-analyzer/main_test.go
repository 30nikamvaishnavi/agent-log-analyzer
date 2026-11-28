package main

import (
	"bytes"
	"encoding/json"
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

	// 4. evaluate -> JSON stdout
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

	// 5. help
	stdout.Reset()
	if err := run([]string{"help"}, &stdout, &stderr); err != nil {
		t.Fatalf("help command failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "USAGE:") {
		t.Fatalf("help output missing USAGE: %s", stdout.String())
	}

	var _ report.Report
}
