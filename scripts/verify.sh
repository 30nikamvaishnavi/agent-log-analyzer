#!/usr/bin/env bash
set -euo pipefail

GO_BIN="${GO_BIN:-go}"
if ! command -v "$GO_BIN" >/dev/null 2>&1 && [ -x /tmp/go/bin/go ]; then
  GO_BIN="/tmp/go/bin/go"
fi

FMT_OUT=$(gofmt -l cmd internal || true)
if [ -n "$FMT_OUT" ]; then
  echo "Unformatted Go files:"
  echo "$FMT_OUT"
  exit 1
fi

"$GO_BIN" vet ./...
"$GO_BIN" test ./...
"$GO_BIN" test -race ./...
"$GO_BIN" test -cover ./...
"$GO_BIN" test -bench=. -benchmem ./...
"$GO_BIN" build -o bin/agent-log-analyzer ./cmd/agent-log-analyzer
./bin/agent-log-analyzer gen --runs 100 --seed 42 --output testdata/sample.jsonl --ground-truth testdata/ground_truth.json
./bin/agent-log-analyzer evaluate --input testdata/sample.jsonl --ground-truth testdata/ground_truth.json
./bin/agent-log-analyzer analyze --input testdata/sample.jsonl
