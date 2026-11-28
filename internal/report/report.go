package report

import (
	"sort"
	"strings"
	"time"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
	"agent-log-analyzer/internal/parser"
)

// CountSummary pairs a category name (failure type or tool) with its failure count.
type CountSummary struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// RunSummary summarizes failure counts and latency for a single run.
type RunSummary struct {
	RunID          string   `json:"run_id"`
	TotalSteps     int      `json:"total_steps"`
	TotalLatencyMS int64    `json:"total_latency_ms"`
	FailureCount   int      `json:"failure_count"`
	FailureTypes   []string `json:"failure_types,omitempty"`
	Status         string   `json:"status"`
}

// TimelineStep captures step-level execution telemetry and detected failures.
type TimelineStep struct {
	Step          int                  `json:"step"`
	Tool          string               `json:"tool"`
	LatencyMS     int64                `json:"latency_ms"`
	Status        string               `json:"status"`
	InputPreview  string               `json:"input_preview,omitempty"`
	OutputPreview string               `json:"output_preview,omitempty"`
	Error         string               `json:"error,omitempty"`
	Failures      []classifier.Failure `json:"failures,omitempty"`
}

// RunTimeline holds the complete ordered execution trace for a run.
type RunTimeline struct {
	RunID          string         `json:"run_id"`
	TotalSteps     int            `json:"total_steps"`
	TotalLatencyMS int64          `json:"total_latency_ms"`
	FailureCount   int            `json:"failure_count"`
	Status         string         `json:"status"`
	Steps          []TimelineStep `json:"steps"`
}

// Report is the canonical aggregated output of the analyzer.
type Report struct {
	GeneratedAt        time.Time            `json:"generated_at"`
	InputFiles         []string             `json:"input_files,omitempty"`
	TimeoutThresholdMS int64                `json:"timeout_threshold_ms"`
	TotalRuns          int                  `json:"total_runs"`
	TotalSteps         int                  `json:"total_steps"`
	TotalFailures      int                  `json:"total_failures"`
	FailingRuns        int                  `json:"failing_runs"`
	ParseErrors        []parser.ParseError  `json:"parse_errors,omitempty"`
	FailuresByType     map[string]int       `json:"failures_by_type"`
	FailuresByTool     map[string]int       `json:"failures_by_tool"`
	TypeSummaries      []CountSummary       `json:"type_summaries"`
	ToolSummaries      []CountSummary       `json:"tool_summaries"`
	TopFailingRuns     []RunSummary         `json:"top_failing_runs"`
	RunTimelines       []RunTimeline        `json:"run_timelines"`
	AllFailures        []classifier.Failure `json:"all_failures"`
}

// Build aggregates parsed runs, parse errors, and classified failures into a Report.
func Build(inputFiles []string, parseRes *parser.ParseResult, engine *classifier.Engine) *Report {
	now := time.Now().UTC()
	var thresholdMS int64
	if engine != nil {
		thresholdMS = engine.Context().TimeoutThresholdMS
	}

	rep := &Report{
		GeneratedAt:        now,
		InputFiles:         append([]string(nil), inputFiles...),
		TimeoutThresholdMS: thresholdMS,
		FailuresByType:     make(map[string]int),
		FailuresByTool:     make(map[string]int),
		AllFailures:        []classifier.Failure{},
		TopFailingRuns:     []RunSummary{},
		RunTimelines:       []RunTimeline{},
		TypeSummaries:      []CountSummary{},
		ToolSummaries:      []CountSummary{},
	}

	if parseRes == nil {
		return rep
	}

	rep.TotalRuns = len(parseRes.Runs)
	rep.TotalSteps = parseRes.TotalSteps
	rep.ParseErrors = append([]parser.ParseError(nil), parseRes.Errors...)

	var allFailures []classifier.Failure
	byRun := make(map[string][]classifier.Failure)
	if engine != nil {
		allFailures, byRun = engine.ClassifyRuns(parseRes.Runs)
	}
	if allFailures != nil {
		rep.AllFailures = allFailures
	}
	rep.TotalFailures = len(rep.AllFailures)

	for _, f := range rep.AllFailures {
		rep.FailuresByType[string(f.Type)]++
		toolName := strings.TrimSpace(f.Tool)
		if toolName == "" {
			toolName = "(none)"
		}
		rep.FailuresByTool[toolName]++
	}

	rep.TypeSummaries = sortCounts(rep.FailuresByType)
	rep.ToolSummaries = sortCounts(rep.FailuresByTool)

	var summaries []RunSummary
	timelines := make([]RunTimeline, 0, len(parseRes.Runs))

	for _, run := range parseRes.Runs {
		runFailures := byRun[run.RunID]
		if len(runFailures) > 0 {
			rep.FailingRuns++
		}

		failuresByStep := make(map[int][]classifier.Failure)
		typeSet := make(map[string]bool)
		var uniqueTypes []string
		for _, f := range runFailures {
			failuresByStep[f.Step] = append(failuresByStep[f.Step], f)
			ft := string(f.Type)
			if !typeSet[ft] {
				typeSet[ft] = true
				uniqueTypes = append(uniqueTypes, ft)
			}
		}
		sort.Strings(uniqueTypes)

		var totalLatency int64
		steps := make([]TimelineStep, 0, len(run.Steps))
		for _, s := range run.Steps {
			totalLatency += s.LatencyMS
			steps = append(steps, TimelineStep{
				Step:          s.Step,
				Tool:          s.Tool,
				LatencyMS:     s.LatencyMS,
				Status:        s.Status,
				InputPreview:  previewText(s.InputText(), 140),
				OutputPreview: previewText(s.OutputText(), 140),
				Error:         s.Error,
				Failures:      failuresByStep[s.Step],
			})
		}

		runStatus := "passed"
		if len(runFailures) > 0 {
			runStatus = "failed"
		}

		timelines = append(timelines, RunTimeline{
			RunID:          run.RunID,
			TotalSteps:     len(run.Steps),
			TotalLatencyMS: totalLatency,
			FailureCount:   len(runFailures),
			Status:         runStatus,
			Steps:          steps,
		})

		if len(runFailures) > 0 {
			summaries = append(summaries, RunSummary{
				RunID:          run.RunID,
				TotalSteps:     len(run.Steps),
				TotalLatencyMS: totalLatency,
				FailureCount:   len(runFailures),
				FailureTypes:   uniqueTypes,
				Status:         runStatus,
			})
		}
	}

	sort.SliceStable(summaries, func(i, j int) bool {
		if summaries[i].FailureCount != summaries[j].FailureCount {
			return summaries[i].FailureCount > summaries[j].FailureCount
		}
		if summaries[i].TotalLatencyMS != summaries[j].TotalLatencyMS {
			return summaries[i].TotalLatencyMS > summaries[j].TotalLatencyMS
		}
		return summaries[i].RunID < summaries[j].RunID
	})

	if len(summaries) > 10 {
		summaries = summaries[:10]
	}
	rep.TopFailingRuns = summaries
	rep.RunTimelines = timelines

	return rep
}

func sortCounts(m map[string]int) []CountSummary {
	out := make([]CountSummary, 0, len(m))
	for k, v := range m {
		out = append(out, CountSummary{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func previewText(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// Keep model imported cleanly for future helpers if needed.
var _ = model.StatusOK
