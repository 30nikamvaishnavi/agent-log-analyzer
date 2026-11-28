package report

import (
	"fmt"
	"io"
	"strings"
)

// WriteMarkdown exports the Report as a structured Markdown document with
// headings, summary tables, failure breakdowns, and per-run execution timelines.
func WriteMarkdown(w io.Writer, rep *Report) error {
	if rep == nil {
		return nil
	}

	fmt.Fprintln(w, "# Agent Log Analysis Report")
	fmt.Fprintln(w)
	fmt.Fprintf(w, "- **Generated At:** `%s`\n", rep.GeneratedAt.Format("2006-01-02T15:04:05Z"))
	if len(rep.InputFiles) > 0 {
		fmt.Fprintf(w, "- **Input Files:** `%s`\n", strings.Join(rep.InputFiles, "`, `"))
	}
	fmt.Fprintf(w, "- **Timeout Threshold:** `%d ms`\n", rep.TimeoutThresholdMS)
	fmt.Fprintln(w)

	fmt.Fprintln(w, "## Summary")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "| Metric | Value |")
	fmt.Fprintln(w, "| --- | ---: |")
	fmt.Fprintf(w, "| Total Runs | %d |\n", rep.TotalRuns)
	fmt.Fprintf(w, "| Failing Runs | %d |\n", rep.FailingRuns)
	fmt.Fprintf(w, "| Total Steps | %d |\n", rep.TotalSteps)
	fmt.Fprintf(w, "| Total Failures | %d |\n", rep.TotalFailures)
	fmt.Fprintf(w, "| Parse Errors | %d |\n", len(rep.ParseErrors))
	fmt.Fprintln(w)

	fmt.Fprintln(w, "## Failures by Type")
	fmt.Fprintln(w)
	if len(rep.TypeSummaries) == 0 {
		fmt.Fprintln(w, "No failures detected.")
	} else {
		fmt.Fprintln(w, "| Failure Type | Count | Share |")
		fmt.Fprintln(w, "| --- | ---: | ---: |")
		for _, item := range rep.TypeSummaries {
			share := 0.0
			if rep.TotalFailures > 0 {
				share = float64(item.Count) / float64(rep.TotalFailures) * 100.0
			}
			fmt.Fprintf(w, "| `%s` | %d | %.1f%% |\n", item.Name, item.Count, share)
		}
	}
	fmt.Fprintln(w)

	fmt.Fprintln(w, "## Failures by Tool")
	fmt.Fprintln(w)
	if len(rep.ToolSummaries) == 0 {
		fmt.Fprintln(w, "No tool failures detected.")
	} else {
		fmt.Fprintln(w, "| Tool | Failures |")
		fmt.Fprintln(w, "| --- | ---: |")
		for _, item := range rep.ToolSummaries {
			fmt.Fprintf(w, "| `%s` | %d |\n", item.Name, item.Count)
		}
	}
	fmt.Fprintln(w)

	fmt.Fprintln(w, "## Top Failing Runs")
	fmt.Fprintln(w)
	if len(rep.TopFailingRuns) == 0 {
		fmt.Fprintln(w, "All runs completed without detected failures.")
	} else {
		fmt.Fprintln(w, "| Run ID | Steps | Latency (ms) | Failures | Failure Types |")
		fmt.Fprintln(w, "| --- | ---: | ---: | ---: | --- |")
		for _, r := range rep.TopFailingRuns {
			fmt.Fprintf(w, "| `%s` | %d | %d | %d | %s |\n",
				r.RunID, r.TotalSteps, r.TotalLatencyMS, r.FailureCount, strings.Join(r.FailureTypes, ", "))
		}
	}
	fmt.Fprintln(w)

	fmt.Fprintln(w, "## Run Execution Timelines")
	fmt.Fprintln(w)
	if len(rep.RunTimelines) == 0 {
		fmt.Fprintln(w, "No runs available.")
	} else {
		for _, tl := range rep.RunTimelines {
			fmt.Fprintf(w, "### Run `%s` (%s — %d steps, %d ms, %d failures)\n\n",
				tl.RunID, tl.Status, tl.TotalSteps, tl.TotalLatencyMS, tl.FailureCount)
			fmt.Fprintln(w, "| Step | Tool | Latency (ms) | Status | Detected Failure & Explanation |")
			fmt.Fprintln(w, "| ---: | --- | ---: | --- | --- |")
			for _, st := range tl.Steps {
				detail := "-"
				if len(st.Failures) > 0 {
					var parts []string
					for _, f := range st.Failures {
						parts = append(parts, fmt.Sprintf("**%s**: %s", f.Type, escapeMD(f.Explanation)))
					}
					detail = strings.Join(parts, "<br>")
				}
				fmt.Fprintf(w, "| %d | `%s` | %d | `%s` | %s |\n",
					st.Step, escapeMD(st.Tool), st.LatencyMS, escapeMD(st.Status), detail)
			}
			fmt.Fprintln(w)
		}
	}

	if len(rep.ParseErrors) > 0 {
		fmt.Fprintln(w, "## Parse Errors")
		fmt.Fprintln(w)
		for _, pe := range rep.ParseErrors {
			fmt.Fprintf(w, "- `%s`\n", escapeMD(pe.Error()))
		}
		fmt.Fprintln(w)
	}

	return nil
}

func escapeMD(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
