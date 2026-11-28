package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/classifier/rules"
	"agent-log-analyzer/internal/generator"
	"agent-log-analyzer/internal/parser"
	"agent-log-analyzer/internal/report"
)

type stringList []string

func (s *stringList) String() string {
	return strings.Join(*s, ",")
}

func (s *stringList) Set(val string) error {
	for _, part := range strings.Split(val, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			*s = append(*s, trimmed)
		}
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printGlobalHelp(stdout)
		return nil
	}

	cmd := args[0]
	switch cmd {
	case "help", "-h", "--help":
		if len(args) > 1 {
			return printSubcommandHelp(args[1], stdout)
		}
		printGlobalHelp(stdout)
		return nil
	case "analyze":
		return runAnalyze(args[1:], stdout, stderr)
	case "gen":
		return runGen(args[1:], stdout, stderr)
	case "evaluate":
		return runEvaluate(args[1:], stdout, stderr)
	case "serve":
		return runServe(args[1:], stdout, stderr)
	default:
		printGlobalHelp(stderr)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func runAnalyze(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var inputs stringList
	var format string
	var outputPath string
	var timeoutMS int64
	var repeatThreshold int
	var maxTokenMB int
	var concurrency int
	var verbose bool

	fs.Var(&inputs, "input", "Input JSONL file path (repeatable or comma-separated)")
	fs.StringVar(&format, "format", "table", "Output format: table, json, or markdown")
	fs.StringVar(&outputPath, "output", "", "Optional output file path (defaults to stdout)")
	fs.Int64Var(&timeoutMS, "timeout-ms", 5000, "Tool latency threshold in milliseconds for tool_timeout detection")
	fs.IntVar(&repeatThreshold, "repeat-threshold", 3, "Minimum identical tool calls in one run to trigger repeated_call_loop")
	fs.IntVar(&maxTokenMB, "max-token-mb", 10, "Maximum JSONL line buffer size in MiB")
	fs.IntVar(&concurrency, "concurrency", 0, "Worker goroutines for multi-file parsing (0 = GOMAXPROCS)")
	fs.BoolVar(&verbose, "verbose", false, "Include step-by-step run execution timelines in terminal output")

	fs.Usage = func() {
		printAnalyzeHelp(stderr)
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	for _, extra := range fs.Args() {
		if strings.TrimSpace(extra) != "" {
			inputs = append(inputs, extra)
		}
	}
	if len(inputs) == 0 {
		return errors.New("analyze requires at least one --input JSONL file")
	}

	format = strings.ToLower(strings.TrimSpace(format))
	if format != "table" && format != "json" && format != "markdown" && format != "md" {
		return fmt.Errorf("unsupported --format %q (expected table, json, or markdown)", format)
	}

	opts := parser.DefaultOptions()
	if maxTokenMB > 0 {
		opts.MaxTokenSize = maxTokenMB * 1024 * 1024
	}
	if concurrency > 0 {
		opts.Concurrency = concurrency
	}

	parseRes, err := parser.ParseFiles(inputs, opts)
	if err != nil {
		return err
	}

	engine := classifier.NewEngine(
		classifier.RuleContext{
			TimeoutThresholdMS: timeoutMS,
			RepeatThreshold:    repeatThreshold,
		},
		rules.DefaultRules()...,
	)

	rep := report.Build(inputs, parseRes, engine)

	var out io.Writer = stdout
	if outputPath != "" {
		if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
		f, err := os.Create(outputPath)
		if err != nil {
			return fmt.Errorf("create output file %s: %w", outputPath, err)
		}
		defer f.Close()
		out = f
	}

	switch format {
	case "json":
		return report.WriteJSON(out, rep)
	case "markdown", "md":
		return report.WriteMarkdown(out, rep)
	default:
		return report.WriteTerminal(out, rep, verbose)
	}
}

func runGen(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var runs int
	var seed int64
	var outputPath string
	var groundTruthPath string
	var timeoutMS int64

	fs.IntVar(&runs, "runs", 100, "Number of synthetic agent runs to generate")
	fs.Int64Var(&seed, "seed", 42, "Deterministic random seed")
	fs.StringVar(&outputPath, "output", "testdata/sample.jsonl", "Output JSONL file path")
	fs.StringVar(&groundTruthPath, "ground-truth", "", "Output ground truth JSON path (defaults to <output-dir>/ground_truth.json)")
	fs.Int64Var(&timeoutMS, "timeout-ms", 5000, "Timeout threshold used when synthesizing timeout failures")

	fs.Usage = func() {
		printGenHelp(stderr)
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if runs <= 0 {
		return fmt.Errorf("--runs must be positive, got %d", runs)
	}
	if groundTruthPath == "" {
		groundTruthPath = filepath.Join(filepath.Dir(outputPath), "ground_truth.json")
	}

	res := generator.Generate(generator.Options{
		Runs:               runs,
		Seed:               seed,
		TimeoutThresholdMS: timeoutMS,
	})

	if err := generator.WriteFiles(res, outputPath, groundTruthPath); err != nil {
		return err
	}

	fmt.Fprintf(stdout, "Generated %d synthetic runs (%d steps, %d injected ground-truth failures) with seed=%d\n",
		res.GroundTruth.TotalRuns, res.GroundTruth.TotalSteps, len(res.GroundTruth.Failures), seed)
	fmt.Fprintf(stdout, "  JSONL Logs:   %s\n", outputPath)
	fmt.Fprintf(stdout, "  Ground Truth: %s\n", groundTruthPath)
	return nil
}

func runEvaluate(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("evaluate", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var inputs stringList
	var groundTruthPath string
	var format string
	var outputPath string
	var timeoutMS int64
	var repeatThreshold int

	fs.Var(&inputs, "input", "Input JSONL file path (repeatable or comma-separated)")
	fs.StringVar(&groundTruthPath, "ground-truth", "testdata/ground_truth.json", "Path to ground truth JSON file")
	fs.StringVar(&format, "format", "table", "Output format: table or json")
	fs.StringVar(&outputPath, "output", "", "Optional output file path (defaults to stdout)")
	fs.Int64Var(&timeoutMS, "timeout-ms", 5000, "Timeout threshold in milliseconds")
	fs.IntVar(&repeatThreshold, "repeat-threshold", 3, "Repeated call loop threshold")

	fs.Usage = func() {
		printEvaluateHelp(stderr)
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	for _, extra := range fs.Args() {
		if strings.TrimSpace(extra) != "" {
			inputs = append(inputs, extra)
		}
	}
	if len(inputs) == 0 {
		return errors.New("evaluate requires --input JSONL file(s)")
	}

	format = strings.ToLower(strings.TrimSpace(format))
	if format != "table" && format != "json" {
		return fmt.Errorf("unsupported --format %q (expected table or json)", format)
	}

	parseRes, err := parser.ParseFiles(inputs, parser.DefaultOptions())
	if err != nil {
		return err
	}

	gt, err := generator.LoadGroundTruth(groundTruthPath)
	if err != nil {
		return err
	}

	engine := classifier.NewEngine(
		classifier.RuleContext{
			TimeoutThresholdMS: timeoutMS,
			RepeatThreshold:    repeatThreshold,
		},
		rules.DefaultRules()...,
	)
	detected, _ := engine.ClassifyRuns(parseRes.Runs)
	eval := generator.Evaluate(detected, gt)

	var out io.Writer = stdout
	if outputPath != "" {
		if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
		f, err := os.Create(outputPath)
		if err != nil {
			return fmt.Errorf("create output file %s: %w", outputPath, err)
		}
		defer f.Close()
		out = f
	}

	if format == "json" {
		return generator.WriteEvaluationJSON(out, eval)
	}
	return generator.WriteEvaluationTerminal(out, eval)
}

func runServe(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var port int
	var webDir string
	var inputPath string
	var groundTruthPath string
	var timeoutMS int64

	fs.IntVar(&port, "port", 8080, "HTTP listen port")
	fs.StringVar(&webDir, "web-dir", "web", "Path to static dashboard directory")
	fs.StringVar(&inputPath, "input", "testdata/sample.jsonl", "Sample JSONL file for initial dashboard load")
	fs.StringVar(&groundTruthPath, "ground-truth", "testdata/ground_truth.json", "Ground truth JSON file for evaluation tab")
	fs.Int64Var(&timeoutMS, "timeout-ms", 5000, "Timeout threshold in milliseconds")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	handler := newServeHandler(webDir, inputPath, groundTruthPath, timeoutMS)

	addr := fmt.Sprintf(":%d", port)
	fmt.Fprintf(stdout, "Serving agent-log-analyzer web dashboard on http://localhost%s\n", addr)
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.ListenAndServe()
}

func newServeHandler(webDir, inputPath, groundTruthPath string, timeoutMS int64) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/sample-data", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		parseRes, err := parser.ParseFiles([]string{inputPath}, parser.DefaultOptions())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		engine := classifier.NewEngine(classifier.RuleContext{TimeoutThresholdMS: timeoutMS, RepeatThreshold: 3}, rules.DefaultRules()...)
		rep := report.Build([]string{filepath.Base(inputPath)}, parseRes, engine)

		var eval *generator.EvaluationReport
		if gt, gtErr := generator.LoadGroundTruth(groundTruthPath); gtErr == nil {
			eval = generator.Evaluate(rep.AllFailures, gt)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"report":     rep,
			"evaluation": eval,
		})
	})

	mux.HandleFunc("/api/analyze", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
		var req struct {
			JSONL     string `json:"jsonl"`
			TimeoutMS int64  `json:"timeout_ms"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON request body", http.StatusBadRequest)
			return
		}
		if req.TimeoutMS <= 0 {
			req.TimeoutMS = timeoutMS
		}
		parseRes, err := parser.ParseReader(strings.NewReader(req.JSONL), "uploaded.jsonl", parser.DefaultOptions())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		engine := classifier.NewEngine(classifier.RuleContext{TimeoutThresholdMS: req.TimeoutMS, RepeatThreshold: 3}, rules.DefaultRules()...)
		rep := report.Build([]string{"uploaded.jsonl"}, parseRes, engine)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"report": rep})
	})

	mux.Handle("/", http.FileServer(http.Dir(webDir)))
	return mux
}

func printGlobalHelp(w io.Writer) {
	fmt.Fprint(w, `agent-log-analyzer — Streaming JSONL Agent Execution Log Analyzer

USAGE:
  agent-log-analyzer <command> [flags]

COMMANDS:
  analyze    Stream JSONL logs, detect failure modes, and export reports (table, json, markdown)
  gen        Generate deterministic synthetic JSONL logs and ground-truth dataset
  evaluate   Measure classifier precision, recall, and F1 against ground truth
  serve      Launch standalone HTTP dashboard backed by the Go analyzer
  help       Show help for a command

EXAMPLES:
  agent-log-analyzer analyze --input testdata/sample.jsonl --verbose
  agent-log-analyzer analyze --input part1.jsonl --input part2.jsonl --format json --output report.json
  agent-log-analyzer analyze --input testdata/sample.jsonl --format markdown --output report.md
  agent-log-analyzer gen --runs 100 --seed 42 --output testdata/sample.jsonl
  agent-log-analyzer evaluate --input testdata/sample.jsonl --ground-truth testdata/ground_truth.json

Run "agent-log-analyzer help <command>" for detailed flags on a subcommand.
`)
}

func printSubcommandHelp(cmd string, w io.Writer) error {
	switch cmd {
	case "analyze":
		printAnalyzeHelp(w)
	case "gen":
		printGenHelp(w)
	case "evaluate":
		printEvaluateHelp(w)
	default:
		printGlobalHelp(w)
	}
	return nil
}

func printAnalyzeHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: agent-log-analyzer analyze --input <file.jsonl> [flags]

Flags:
  --input <path>          Input JSONL file (repeatable or comma-separated)
  --format <fmt>          Output format: table, json, markdown (default: table)
  --output <path>         Write report to file instead of stdout
  --timeout-ms <ms>       Latency threshold in milliseconds (default: 5000)
  --repeat-threshold <n>  Repeated identical call threshold (default: 3)
  --max-token-mb <mb>     Scanner max line buffer size in MiB (default: 10)
  --concurrency <n>       Worker goroutines for concurrent parsing (default: GOMAXPROCS)
  --verbose               Include per-run step execution timelines in table mode
`)
}

func printGenHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: agent-log-analyzer gen [flags]

Flags:
  --runs <n>              Number of synthetic runs to generate (default: 100)
  --seed <n>              Deterministic PRNG seed (default: 42)
  --output <path>         Output JSONL path (default: testdata/sample.jsonl)
  --ground-truth <path>   Output ground-truth JSON path (default: <output-dir>/ground_truth.json)
  --timeout-ms <ms>       Timeout threshold used in generated timeout cases (default: 5000)
`)
}

func printEvaluateHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: agent-log-analyzer evaluate --input <file.jsonl> --ground-truth <gt.json> [flags]

Flags:
  --input <path>          Input JSONL file(s)
  --ground-truth <path>   Ground-truth JSON file (default: testdata/ground_truth.json)
  --format <fmt>          Output format: table or json (default: table)
  --output <path>         Write evaluation report to file instead of stdout
  --timeout-ms <ms>       Latency threshold in milliseconds (default: 5000)
  --repeat-threshold <n>  Repeated identical call threshold (default: 3)
`)
}
