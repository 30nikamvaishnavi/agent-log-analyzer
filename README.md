# agent-log-analyzer

A streaming JSON Lines (JSONL) agent execution log analyzer written in Go 1.22+. It parses multi-file execution traces concurrently, detects seven agent failure modes through a pluggable rule engine, exports terminal/JSON/Markdown reports, generates deterministic synthetic datasets, evaluates classifier precision/recall/F1 against ground truth, and includes a web preview dashboard.

---

## Architecture

```text
agent-log-analyzer/
├── cmd/
│   └── agent-log-analyzer/
│       ├── main.go                 # CLI commands: analyze, gen, evaluate, serve, help
│       └── main_test.go
├── internal/
│   ├── model/
│   │   ├── log.go                  # LogEntry & Run structs, validation, canonical JSON helpers
│   │   └── log_test.go
│   ├── parser/
│   │   ├── parser.go               # Streaming bufio.Scanner parser + concurrent worker pool
│   │   └── parser_test.go          # Table-driven tests + BenchmarkParseReader
│   ├── classifier/
│   │   ├── rule.go                 # Pluggable Rule interface, FailureType, RuleContext
│   │   ├── classifier.go           # Engine + overlapping-rule precedence deduplication
│   │   ├── classifier_test.go
│   │   └── rules/
│   │       ├── registry.go         # DefaultRules() registry
│   │       ├── timeout.go          # tool_timeout
│   │       ├── tool_error.go       # tool_error
│   │       ├── invalid_arguments.go# invalid_arguments
│   │       ├── repeated_call.go    # repeated_call_loop
│   │       ├── premature_stop.go   # premature_stop
│   │       ├── ungrounded_number.go# ungrounded_number
│   │       ├── unit_mismatch.go    # unit_mismatch
│   │       └── rules_test.go
│   ├── report/
│   │   ├── report.go               # Report aggregation & per-run timelines
│   │   ├── terminal.go             # Aligned text/tabwriter output
│   │   ├── json.go                 # Machine-readable JSON output
│   │   ├── markdown.go             # Structured Markdown report
│   │   └── report_test.go
│   └── generator/
│       ├── generator.go            # Deterministic synthetic JSONL & ground-truth generator
│       ├── accuracy.go             # TP/FP/FN, Precision, Recall, F1 evaluator
│       └── generator_test.go
├── testdata/
│   ├── sample.jsonl                # Synthetic sample dataset (100 runs, seed 42)
│   └── ground_truth.json           # Matching synthetic ground-truth labels
├── web/                            # Standalone Go-served static dashboard (HTML/CSS/JS)
├── src/ & server.ts                # Interactive React + Express web preview dashboard
├── scripts/verify.sh               # Local formatting, vet, test, race, cover, bench script
├── .github/workflows/ci.yml        # GitHub Actions CI workflow
├── Dockerfile                      # Multi-stage non-root container build
├── Makefile
├── go.mod
├── README.md
└── LICENSE
```

Core analysis packages (`internal/*`) have zero dependency on any web UI or external APIs.

---

## Features

- **Streaming JSONL Parser**: Uses `bufio.Scanner` with configurable initial and maximum token buffer sizes (default 10 MiB per line) so large files stream without loading entire logs into memory. Malformed JSON or invalid records produce line-number-aware errors without aborting valid entries.
- **Concurrent Multi-File Ingestion**: Parses multiple JSONL input files concurrently using a bounded goroutine worker pool and channel fan-in.
- **Pluggable Rule Engine**: Implement `classifier.Rule` (`Name()`, `Type()`, `Description()`, `Classify(run, ctx)`) and pass it to `classifier.NewEngine(...)` or `engine.Register(...)`.
- **Multi-Format Reporting**: Terminal tables (`table`), structured `json`, and `markdown`.
- **Synthetic Generator & Accuracy Evaluator**: Reproducible seeded dataset generation (`--runs`, `--seed`) paired with per-failure-mode Precision, Recall, F1, and confusion counts (`TP`, `FP`, `FN`).
- **Web Preview Dashboard**: Dark developer-console UI with KPI summaries, failure distribution charts, run timeline explorer, failure detail panel, evaluation table, and JSONL upload / synthetic generation controls.

---

## Failure Taxonomy & Overlapping-Rule Behavior

| Failure Type | Detection Scope | Description |
| --- | --- | --- |
| `tool_timeout` | Step-level | Detects `status == "timeout"`, timeout error strings (`timeout`, `timed out`, `deadline exceeded`), or non-final tool latency exceeding `--timeout-ms`. |
| `invalid_arguments` | Step-level | Detects structured validation payloads (`INVALID_ARGUMENT`, `validation_error`, `invalid_fields`) and argument validation error messages. |
| `tool_error` | Step-level | Detects general tool execution failures (`status == "error"`/`"failed"` or non-empty `error` field). |
| `repeated_call_loop` | Run-level | Detects the same tool called with identical canonicalized JSON input 3 or more times (`--repeat-threshold`) within a single run. |
| `premature_stop` | Run-level | Detects runs that terminate without a valid, non-empty `final_answer` step. |
| `ungrounded_number` | Run-level | Detects standalone numeric claims in the final answer absent from tool outputs in that run (normalizing commas, currencies, percentages, trailing zeros, and ignoring dates/list prefixes). |
| `unit_mismatch` | Step-level | Detects conflicting units between tool input expectations and tool output (`meters`, `kilometers`, `seconds`, `minutes`, `hours`, `kilograms`, `grams`, `celsius`, `fahrenheit`, `kelvin`, `miles`, `feet`, `pounds`). |

### Overlapping-Rule Precedence

When multiple step-level error rules match the same `(run_id, step)`, the engine applies a root-cause hierarchy:

`tool_timeout` > `invalid_arguments` > `tool_error`

If a step triggers `tool_timeout` or `invalid_arguments`, a generic `tool_error` on that exact same `(run_id, step)` is suppressed so a single failure is not double-counted. Orthogonal rules (`repeated_call_loop`, `unit_mismatch`, `ungrounded_number`, `premature_stop`) remain preserved alongside step-level errors.

---

## Installation & Build

Requires **Go 1.22+**.

```bash
git clone https://github.com/30nikamvaishnavi/agent-log-analyzer.git
cd agent-log-analyzer

# Build the CLI binary
make build
# or:
go build -o bin/agent-log-analyzer ./cmd/agent-log-analyzer
```

---

## Example JSONL Input

Each line represents one execution step (`run_id`, `step`, `tool`, `input`, `output`, `error`, `latency_ms`, `status`):

```json
{"run_id":"synth-run-0001","step":1,"tool":"database_query","input":{"city":"Seattle","query":"SELECT * FROM shipments"},"error":"query timed out after 7395ms","latency_ms":7395,"status":"timeout","synthetic":true}
{"run_id":"synth-run-0001","step":2,"tool":"final_answer","output":"[SYNTHETIC] Unable to retrieve shipment metrics because the database request timed out.","latency_ms":14,"status":"final","synthetic":true}
{"run_id":"synth-run-0002","step":1,"tool":"pricing_api","input":{"currency":"USD","sku":"SKU-209"},"error":"upstream HTTP 503 service unavailable","latency_ms":230,"status":"error","synthetic":true}
{"run_id":"synth-run-0002","step":2,"tool":"final_answer","output":"[SYNTHETIC] Pricing service returned an upstream error; please retry shortly.","latency_ms":12,"status":"final","synthetic":true}
{"run_id":"synth-run-0003","step":1,"tool":"inventory_check","input":{"quantity":-5},"output":{"code":"INVALID_ARGUMENT","invalid_fields":["sku","quantity"]},"error":"validation failed: missing required parameter sku and quantity cannot be negative","latency_ms":18,"status":"error","synthetic":true}
{"run_id":"synth-run-0003","step":2,"tool":"final_answer","output":"[SYNTHETIC] Inventory check could not proceed due to invalid arguments.","latency_ms":11,"status":"final","synthetic":true}
```

---

## CLI Usage

```bash
# Analyze a single log file (terminal table)
./bin/agent-log-analyzer analyze --input testdata/sample.jsonl

# Analyze multiple files concurrently with verbose step timelines
./bin/agent-log-analyzer analyze --input logs_part1.jsonl --input logs_part2.jsonl --verbose

# Export JSON or Markdown reports
./bin/agent-log-analyzer analyze --input testdata/sample.jsonl --format json --output report.json
./bin/agent-log-analyzer analyze --input testdata/sample.jsonl --format markdown --output report.md

# Generate deterministic synthetic logs + ground truth
./bin/agent-log-analyzer gen --runs 100 --seed 42 --output testdata/sample.jsonl

# Evaluate classifier against synthetic ground truth
./bin/agent-log-analyzer evaluate --input testdata/sample.jsonl --ground-truth testdata/ground_truth.json

# Launch Go-served standalone web dashboard
./bin/agent-log-analyzer serve --port 8080

# Show CLI help
./bin/agent-log-analyzer help
```

---

## Actual Observed Outputs (Synthetic Seed 42, 100 Runs)

> **Important Notice**: The dataset in `testdata/sample.jsonl` is **synthetic** (`"synthetic": true`), generated deterministically with `--runs 100 --seed 42`. Synthetic evaluation metrics verify agreement between the rule engine and synthetic fault injection; they do **not** establish real-world classifier performance on production agent logs.

### Evaluation Output (`./bin/agent-log-analyzer evaluate --input testdata/sample.jsonl --ground-truth testdata/ground_truth.json`)

```text
CLASSIFIER ACCURACY EVALUATION
========================================================================
Notice: SYNTHETIC DATA ONLY: Generated deterministically for testing and evaluation; does not reflect real-world production classifier performance.

FAILURE TYPE        SUPPORT  TP  FP  FN  PRECISION  RECALL  F1
tool_timeout        13       13  0   0   1.0000     1.0000  1.0000
tool_error          11       11  0   0   1.0000     1.0000  1.0000
invalid_arguments   14       14  0   0   1.0000     1.0000  1.0000
repeated_call_loop  17       17  0   0   1.0000     1.0000  1.0000
premature_stop      23       23  0   0   1.0000     1.0000  1.0000
ungrounded_number   10       10  0   0   1.0000     1.0000  1.0000
unit_mismatch       8        8   0   0   1.0000     1.0000  1.0000
OVERALL (MICRO)     96       96  0   0   1.0000     1.0000  1.0000

Macro F1: 1.0000 | Total Ground Truth: 96 | Total Detected: 96
```

### Terminal Report Output (`./bin/agent-log-analyzer analyze --input testdata/sample.jsonl`)

```text
AGENT LOG ANALYZER REPORT
========================================================================
Total Runs         100
Failing Runs       70
Total Steps        277
Total Failures     96
Parse Errors       0
Timeout Threshold  5000 ms

FAILURES BY TYPE
------------------------------------------------------------------------
FAILURE TYPE        COUNT  SHARE
premature_stop      23     24.0%
repeated_call_loop  17     17.7%
invalid_arguments   14     14.6%
tool_timeout        13     13.5%
tool_error          11     11.5%
ungrounded_number   10     10.4%
unit_mismatch       8      8.3%

FAILURES BY TOOL
------------------------------------------------------------------------
TOOL             COUNT
database_query   28
inventory_check  25
pricing_api      18
distance_calc    13
final_answer     10
metrics_fetch    1
weather_lookup   1
```

---

## Testing & Benchmarks

Run the complete verification suite:

```bash
go test ./...
go test -race ./...
go test -cover ./...
go test -bench=. -benchmem ./...
```

### Actual Observed Coverage (`go test -cover ./...`)

```text
ok  	agent-log-analyzer/cmd/agent-log-analyzer	0.067s	coverage: 66.2% of statements
ok  	agent-log-analyzer/internal/classifier	0.006s	coverage: 76.0% of statements
ok  	agent-log-analyzer/internal/classifier/rules	0.040s	coverage: 79.5% of statements
ok  	agent-log-analyzer/internal/generator	0.018s	coverage: 74.6% of statements
ok  	agent-log-analyzer/internal/model	(cached)	coverage: 77.6% of statements
ok  	agent-log-analyzer/internal/parser	0.095s	coverage: 87.6% of statements
ok  	agent-log-analyzer/internal/report	0.008s	coverage: 86.5% of statements
```

### Actual Observed Benchmark (`go test -bench=. -benchmem ./...`)

Measured on `linux/amd64` (`Intel(R) Xeon(R) 6985P-C`), 1,000 JSONL lines per iteration:

```text
BenchmarkParseReader-2   	     255	   4670323 ns/op	 1309045 B/op	    6047 allocs/op
```

---

## Web Preview Dashboard

Two dashboard setups are included:

1. **Interactive Preview Server (Node/Express + React on port 3000)**:
   ```bash
   npm install
   npm run dev
   ```
   Routes `/api/sample-data`, `/api/analyze`, `/api/generate`, and `/api/export-markdown` invoke the compiled Go CLI binary (`bin/agent-log-analyzer`).
2. **Standalone Go Static Dashboard (`web/`)**:
   ```bash
   ./bin/agent-log-analyzer serve --port 8080
   ```

---

## Docker & CI

### Docker

Build and run the multi-stage non-root container:

```bash
docker build -t agent-log-analyzer:latest .
docker run --rm -v "$(pwd)/testdata:/data" agent-log-analyzer:latest analyze --input /data/sample.jsonl
```

*(Note: Docker CLI/daemon was not present in the build sandbox, so the Docker image build is configured for CI and local Docker environments.)*

### GitHub Actions CI

`.github/workflows/ci.yml` runs on pushes and pull requests to `main`/`master`:
- `gofmt` formatting verification
- `go vet ./...`
- `go test -cover ./...`
- `go test -race ./...`
- `go test -bench=. -benchmem -benchtime=200ms ./...`
- CLI binary build + end-to-end `gen` / `evaluate` / `analyze` smoke test
- Docker image build validation

---

## Limitations & Future Improvements

### Current Limitations
- **Heuristic Rule Scope**: `ungrounded_number` matches exact normalized floats/percentages rather than arithmetic derivations (e.g., summing two tool outputs into a derived total).
- **Unit Coverage**: `unit_mismatch` focuses on standard physical units (length, time, mass, temperature) and explicit JSON unit keys or numeric+unit phrases.
- **Single-Process In-Memory Aggregation**: While JSONL files stream line-by-line during parsing, parsed `Run` slices are held in memory during classification and report generation.

### Future Improvements
- Support arithmetic derivation checks in `ungrounded_number` (e.g., sums, differences, averages of tool outputs).
- Add streaming NDJSON report output for multi-gigabyte log archives.
- Add configurable YAML/JSON rule profiles for custom domain-specific failure policies.
