BINARY := bin/agent-log-analyzer
GO ?= go

.PHONY: all build test race cover bench fmt vet lint gen analyze evaluate clean docker-build

all: fmt vet test race build

build:
	@mkdir -p bin
	$(GO) build -o $(BINARY) ./cmd/agent-log-analyzer

test:
	$(GO) test -v ./...

race:
	$(GO) test -race ./...

cover:
	$(GO) test -cover ./...

bench:
	$(GO) test -bench=. -benchmem ./...

fmt:
	@test -z "$$(gofmt -l cmd internal)" || (echo "Run gofmt -w cmd internal" && exit 1)

vet:
	$(GO) vet ./...

gen: build
	./$(BINARY) gen --runs 100 --seed 42 --output testdata/sample.jsonl --ground-truth testdata/ground_truth.json

analyze: build
	./$(BINARY) analyze --input testdata/sample.jsonl --format table

evaluate: build
	./$(BINARY) evaluate --input testdata/sample.jsonl --ground-truth testdata/ground_truth.json

docker-build:
	docker build -t agent-log-analyzer:latest .

clean:
	rm -rf bin
