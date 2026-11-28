package generator_test

import (
	"bytes"
	"strings"
	"testing"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/classifier/rules"
	"agent-log-analyzer/internal/generator"
	"agent-log-analyzer/internal/parser"
)

func TestGenerateDeterministicReproducibility(t *testing.T) {
	opts := generator.Options{Runs: 25, Seed: 42, TimeoutThresholdMS: 5000}
	resA := generator.Generate(opts)
	resB := generator.Generate(opts)

	if len(resA.Entries) == 0 || len(resA.Entries) != len(resB.Entries) {
		t.Fatalf("entry count mismatch or empty: %d vs %d", len(resA.Entries), len(resB.Entries))
	}
	if !resA.GroundTruth.Synthetic {
		t.Error("expected GroundTruth.Synthetic to be true")
	}

	var bufA, bufB bytes.Buffer
	if err := generator.WriteJSONL(&bufA, resA.Entries); err != nil {
		t.Fatalf("WriteJSONL A: %v", err)
	}
	if err := generator.WriteJSONL(&bufB, resB.Entries); err != nil {
		t.Fatalf("WriteJSONL B: %v", err)
	}
	if bufA.String() != bufB.String() {
		t.Error("same seed produced different synthetic JSONL output")
	}
}

func TestAccuracyCalculationEdgeCasesAndSafeDivision(t *testing.T) {
	gt := &generator.GroundTruthDataset{
		Synthetic: true,
		Failures: []generator.GroundTruthFailure{
			{RunID: "r1", Step: 1, Tool: "db", Type: classifier.FailureToolTimeout},
			{RunID: "r2", Step: 2, Tool: "api", Type: classifier.FailureToolError},
		},
	}
	detected := []classifier.Failure{
		{RunID: "r1", Step: 1, Tool: "db", Type: classifier.FailureToolTimeout},    // TP
		{RunID: "r3", Step: 1, Tool: "calc", Type: classifier.FailureUnitMismatch}, // FP
	}

	eval := generator.Evaluate(detected, gt)
	if eval.Overall.TP != 1 || eval.Overall.FP != 1 || eval.Overall.FN != 1 {
		t.Fatalf("unexpected overall counts: %+v", eval.Overall)
	}
	if eval.Overall.Precision != 0.5 || eval.Overall.Recall != 0.5 || eval.Overall.MicroF1 != 0.5 {
		t.Fatalf("unexpected overall metrics: %+v", eval.Overall)
	}

	// Verify zero denominators yield 0.0 cleanly (no NaN)
	emptyEval := generator.Evaluate(nil, &generator.GroundTruthDataset{})
	if emptyEval.Overall.Precision != 0 || emptyEval.Overall.Recall != 0 || emptyEval.Overall.MicroF1 != 0 {
		t.Fatalf("expected zeros on empty evaluation, got %+v", emptyEval.Overall)
	}
}

func TestEndToEndSyntheticEvaluation(t *testing.T) {
	opts := generator.Options{Runs: 100, Seed: 42, TimeoutThresholdMS: 5000}
	genRes := generator.Generate(opts)

	var buf bytes.Buffer
	if err := generator.WriteJSONL(&buf, genRes.Entries); err != nil {
		t.Fatalf("WriteJSONL: %v", err)
	}

	parseRes, err := parser.ParseReader(strings.NewReader(buf.String()), "synthetic.jsonl", parser.DefaultOptions())
	if err != nil {
		t.Fatalf("ParseReader: %v", err)
	}
	if len(parseRes.Errors) > 0 {
		t.Fatalf("unexpected parse errors on generated logs: %+v", parseRes.Errors)
	}

	engine := classifier.NewEngine(
		classifier.RuleContext{TimeoutThresholdMS: opts.TimeoutThresholdMS, RepeatThreshold: 3},
		rules.DefaultRules()...,
	)
	detected, _ := engine.ClassifyRuns(parseRes.Runs)
	eval := generator.Evaluate(detected, &genRes.GroundTruth)

	for _, row := range eval.PerType {
		if row.Support == 0 {
			t.Errorf("failure type %s had 0 ground truth support in 100 generated runs", row.Type)
		}
		if row.FP != 0 || row.FN != 0 {
			t.Errorf("type %s had mismatch: TP=%d FP=%d FN=%d", row.Type, row.TP, row.FP, row.FN)
		}
	}
	if len(eval.Mismatches) > 0 {
		t.Errorf("unexpected mismatches: %+v", eval.Mismatches)
	}
}
