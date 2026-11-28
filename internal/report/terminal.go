package report

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// WriteTerminal renders an aligned human-readable summary report to w.
// When verbose is true, per-run step execution timelines are also included.
func WriteTerminal(w io.Writer, rep *Report, verbose bool) error {
	if rep == nil {
		return nil
	}

	fmt.Fprintln(w, "AGENT LOG ANALYZER REPORT")
	fmt.Fprintln(w, strings.Repeat("=", 72))

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintf(tw, "Total Runs\t%d\n", rep.TotalRuns)
	fmt.Fprintf(tw, "Failing Runs\t%d\n", rep.FailingRuns)
	fmt.Fprintf(tw, "Total Steps\t%d\n", rep.TotalSteps)
	fmt.Fprintf(tw, "Total Failures\t%d\n", rep.TotalFailures)
	fmt.Fprintf(tw, "Parse Errors\t%d\n", len(rep.ParseErrors))
	fmt.Fprintf(tw, "Timeout Threshold\t%d ms\n", rep.TimeoutThresholdMS)
	if err := tw.Flush(); err != nil {
		return err
	}

	fmt.Fprintln(w, "\nFAILURES BY TYPE")
	fmt.Fprintln(w, strings.Repeat("-", 72))
	if len(rep.TypeSummaries) == 0 {
		fmt.Fprintln(w, "No failures detected.")
	} else {
		tw = tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "FAILURE TYPE\tCOUNT\tSHARE")
		for _, item := range rep.TypeSummaries {
			share := 0.0
			if rep.TotalFailures > 0 {
				share = float64(item.Count) / float64(rep.TotalFailures) * 100.0
			}
			fmt.Fprintf(tw, "%s\t%d\t%.1f%%\n", item.Name, item.Count, share)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	fmt.Fprintln(w, "\nFAILURES BY TOOL")
	fmt.Fprintln(w, strings.Repeat("-", 72))
	if len(rep.ToolSummaries) == 0 {
		fmt.Fprintln(w, "No tool failures detected.")
	} else {
		tw = tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "TOOL\tCOUNT")
		for _, item := range rep.ToolSummaries {
			fmt.Fprintf(tw, "%s\t%d\n", item.Name, item.Count)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	fmt.Fprintln(w, "\nTOP FAILING RUNS")
	fmt.Fprintln(w, strings.Repeat("-", 72))
	if len(rep.TopFailingRuns) == 0 {
		fmt.Fprintln(w, "All runs completed without detected failures.")
	} else {
		tw = tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "RUN ID\tSTEPS\tLATENCY (ms)\tFAILURES\tTYPES")
		for _, r := range rep.TopFailingRuns {
			fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%s\n", r.RunID, r.TotalSteps, r.TotalLatencyMS, r.FailureCount, strings.Join(r.FailureTypes, ", "))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	if verbose && len(rep.RunTimelines) > 0 {
		fmt.Fprintln(w, "\nRUN EXECUTION TIMELINES")
		fmt.Fprintln(w, strings.Repeat("-", 72))
		for _, tl := range rep.RunTimelines {
			fmt.Fprintf(w, "\nRun: %s (status=%s, steps=%d, latency=%dms, failures=%d)\n",
				tl.RunID, tl.Status, tl.TotalSteps, tl.TotalLatencyMS, tl.FailureCount)
			tw = tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "  STEP\tTOOL\tLATENCY\tSTATUS\tDETECTED FAILURES")
			for _, st := range tl.Steps {
				var msgs []string
				for _, f := range st.Failures {
					msgs = append(msgs, fmt.Sprintf("[%s] %s", f.Type, f.Explanation))
				}
				failDesc := "-"
				if len(msgs) > 0 {
					failDesc = strings.Join(msgs, "; ")
				}
				fmt.Fprintf(tw, "  %d\t%s\t%dms\t%s\t%s\n", st.Step, st.Tool, st.LatencyMS, st.Status, failDesc)
			}
			if err := tw.Flush(); err != nil {
				return err
			}
		}
	}

	if len(rep.ParseErrors) > 0 {
		fmt.Fprintln(w, "\nPARSE ERRORS")
		fmt.Fprintln(w, strings.Repeat("-", 72))
		for _, pe := range rep.ParseErrors {
			fmt.Fprintf(w, "- %s\n", pe.Error())
		}
	}

	return nil
}
