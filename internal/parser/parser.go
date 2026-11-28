package parser

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"sync"

	"agent-log-analyzer/internal/model"
)

const (
	// DefaultInitialBufferSize is the initial bufio.Scanner buffer size (64 KiB).
	DefaultInitialBufferSize = 64 * 1024
	// DefaultMaxTokenSize is the maximum JSONL line size supported by default (10 MiB).
	DefaultMaxTokenSize = 10 * 1024 * 1024
)

// Options configures streaming JSONL parsing and concurrency.
type Options struct {
	InitialBufferSize int
	MaxTokenSize      int
	Concurrency       int
}

// DefaultOptions returns production defaults for the streaming parser.
func DefaultOptions() Options {
	return Options{
		InitialBufferSize: DefaultInitialBufferSize,
		MaxTokenSize:      DefaultMaxTokenSize,
		Concurrency:       runtime.GOMAXPROCS(0),
	}
}

func (o Options) normalized() Options {
	if o.InitialBufferSize <= 0 {
		o.InitialBufferSize = DefaultInitialBufferSize
	}
	if o.MaxTokenSize <= 0 {
		o.MaxTokenSize = DefaultMaxTokenSize
	}
	if o.MaxTokenSize < o.InitialBufferSize {
		o.MaxTokenSize = o.InitialBufferSize
	}
	if o.Concurrency <= 0 {
		o.Concurrency = runtime.GOMAXPROCS(0)
		if o.Concurrency <= 0 {
			o.Concurrency = 1
		}
	}
	return o
}

// ParseError captures a line-number-aware JSONL parsing or validation failure.
type ParseError struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Message string `json:"message"`
	Raw     string `json:"raw,omitempty"`
}

func (e ParseError) Error() string {
	if e.File != "" {
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Message)
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Message)
}

// ParseResult aggregates parsed runs, ordered run IDs, total steps, and non-fatal line errors.
type ParseResult struct {
	Runs       []model.Run  `json:"runs"`
	TotalSteps int          `json:"total_steps"`
	Errors     []ParseError `json:"errors,omitempty"`
}

type fileParseOutput struct {
	index   int
	entries []model.LogEntry
	errors  []ParseError
	openErr error
}

// ParseReader streams JSONL entries from an io.Reader using bufio.Scanner.
func ParseReader(r io.Reader, sourceName string, opts Options) (*ParseResult, error) {
	opts = opts.normalized()
	entries, parseErrs, scanErr := scanReader(r, sourceName, opts)
	if scanErr != nil {
		return nil, scanErr
	}
	runs := groupRuns(entries)
	return &ParseResult{
		Runs:       runs,
		TotalSteps: len(entries),
		Errors:     parseErrs,
	}, nil
}

// ParseFiles parses one or more JSONL files concurrently using a bounded worker pool.
// Each worker streams its file independently into local slices and emits over a channel,
// ensuring thread safety without lock contention during scanning.
func ParseFiles(paths []string, opts Options) (*ParseResult, error) {
	if len(paths) == 0 {
		return &ParseResult{}, nil
	}
	opts = opts.normalized()

	type job struct {
		index int
		path  string
	}

	workerCount := opts.Concurrency
	if len(paths) < workerCount {
		workerCount = len(paths)
	}

	jobs := make(chan job, len(paths))
	results := make(chan fileParseOutput, len(paths))

	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				out := fileParseOutput{index: j.index}
				f, err := os.Open(j.path)
				if err != nil {
					out.openErr = fmt.Errorf("open %s: %w", j.path, err)
					results <- out
					continue
				}
				entries, parseErrs, scanErr := scanReader(f, j.path, opts)
				closeErr := f.Close()
				if scanErr != nil {
					out.openErr = scanErr
				} else if closeErr != nil {
					out.openErr = fmt.Errorf("close %s: %w", j.path, closeErr)
				}
				out.entries = entries
				out.errors = parseErrs
				results <- out
			}
		}()
	}

	for i, p := range paths {
		jobs <- job{index: i, path: p}
	}
	close(jobs)

	wg.Wait()
	close(results)

	ordered := make([]fileParseOutput, len(paths))
	for res := range results {
		ordered[res.index] = res
	}

	var allEntries []model.LogEntry
	var allErrors []ParseError
	for _, res := range ordered {
		if res.openErr != nil {
			return nil, res.openErr
		}
		allEntries = append(allEntries, res.entries...)
		allErrors = append(allErrors, res.errors...)
	}

	runs := groupRuns(allEntries)
	return &ParseResult{
		Runs:       runs,
		TotalSteps: len(allEntries),
		Errors:     allErrors,
	}, nil
}

func scanReader(r io.Reader, sourceName string, opts Options) ([]model.LogEntry, []ParseError, error) {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, opts.InitialBufferSize)
	scanner.Buffer(buf, opts.MaxTokenSize)

	var entries []model.LogEntry
	var parseErrs []ParseError
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var entry model.LogEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			parseErrs = append(parseErrs, ParseError{
				File:    sourceName,
				Line:    lineNum,
				Message: fmt.Sprintf("malformed JSON: %v", err),
				Raw:     truncateRaw(string(line), 200),
			})
			continue
		}
		if err := entry.Validate(); err != nil {
			parseErrs = append(parseErrs, ParseError{
				File:    sourceName,
				Line:    lineNum,
				Message: fmt.Sprintf("validation failed: %v", err),
				Raw:     truncateRaw(string(line), 200),
			})
			continue
		}

		entry.SourceFile = sourceName
		entry.LineNumber = lineNum
		entries = append(entries, entry)
	}

	if err := scanner.Err(); err != nil {
		return entries, parseErrs, fmt.Errorf("%s: scanner error after line %d: %w", sourceName, lineNum, err)
	}
	return entries, parseErrs, nil
}

func groupRuns(entries []model.LogEntry) []model.Run {
	if len(entries) == 0 {
		return nil
	}
	runMap := make(map[string][]model.LogEntry)
	order := make([]string, 0)
	for _, e := range entries {
		if _, exists := runMap[e.RunID]; !exists {
			order = append(order, e.RunID)
		}
		runMap[e.RunID] = append(runMap[e.RunID], e)
	}

	sort.Strings(order)
	runs := make([]model.Run, 0, len(order))
	for _, id := range order {
		steps := runMap[id]
		sort.SliceStable(steps, func(i, j int) bool {
			if steps[i].Step == steps[j].Step {
				return steps[i].LineNumber < steps[j].LineNumber
			}
			return steps[i].Step < steps[j].Step
		})
		runs = append(runs, model.Run{
			RunID: id,
			Steps: steps,
		})
	}
	return runs
}

func truncateRaw(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
