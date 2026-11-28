package generator

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"text/tabwriter"

	"agent-log-analyzer/internal/classifier"
)

// TypeEvaluation holds precision, recall, F1, and confusion counts for a single failure type.
type TypeEvaluation struct {
	Type      classifier.FailureType `json:"type"`
	TP        int                    `json:"true_positives"`
	FP        int                    `json:"false_positives"`
	FN        int                    `json:"false_negatives"`
	Support   int                    `json:"support"`
	Precision float64                `json:"precision"`
	Recall    float64                `json:"recall"`
	F1        float64                `json:"f1_score"`
}

// OverallMetrics aggregates micro-averaged and macro-averaged classification metrics.
type OverallMetrics struct {
	TP        int     `json:"true_positives"`
	FP        int     `json:"false_positives"`
	FN        int     `json:"false_negatives"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
	MicroF1   float64 `json:"micro_f1"`
	MacroF1   float64 `json:"macro_f1"`
}

// MismatchDetail records an individual false positive or false negative for inspection.
type MismatchDetail struct {
	Kind   string                 `json:"kind"` // "false_positive" or "false_negative"
	RunID  string                 `json:"run_id"`
	Step   int                    `json:"step"`
	Tool   string                 `json:"tool,omitempty"`
	Type   classifier.FailureType `json:"type"`
	Detail string                 `json:"detail,omitempty"`
}

// EvaluationReport summarizes classifier accuracy against ground truth.
type EvaluationReport struct {
	Synthetic        bool             `json:"synthetic"`
	Notice           string           `json:"notice,omitempty"`
	TotalGroundTruth int              `json:"total_ground_truth"`
	TotalDetected    int              `json:"total_detected"`
	Overall          OverallMetrics   `json:"overall"`
	PerType          []TypeEvaluation `json:"per_type"`
	Mismatches       []MismatchDetail `json:"mismatches,omitempty"`
}

type failureKey struct {
	runID string
	step  int
	ftype classifier.FailureType
}

// LoadGroundTruth reads and decodes a GroundTruthDataset JSON file.
func LoadGroundTruth(path string) (*GroundTruthDataset, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read ground truth %s: %w", path, err)
	}
	var ds GroundTruthDataset
	if err := json.Unmarshal(data, &ds); err != nil {
		return nil, fmt.Errorf("parse ground truth %s: %w", path, err)
	}
	return &ds, nil
}

// Evaluate compares detected failures against ground truth using exact (run_id, step, type) matching.
// Uses safe division whenever denominators are zero.
func Evaluate(detected []classifier.Failure, gt *GroundTruthDataset) *EvaluationReport {
	var gtList []GroundTruthFailure
	synthetic := false
	notice := ""
	if gt != nil {
		gtList = gt.Failures
		synthetic = gt.Synthetic
		notice = gt.Notice
	}

	gtMap := make(map[failureKey]GroundTruthFailure, len(gtList))
	for _, g := range gtList {
		k := failureKey{runID: g.RunID, step: g.Step, ftype: g.Type}
		gtMap[k] = g
	}

	detMap := make(map[failureKey]classifier.Failure, len(detected))
	for _, d := range detected {
		k := failureKey{runID: d.RunID, step: d.Step, ftype: d.Type}
		detMap[k] = d
	}

	tpByType := make(map[classifier.FailureType]int)
	fpByType := make(map[classifier.FailureType]int)
	fnByType := make(map[classifier.FailureType]int)
	supportByType := make(map[classifier.FailureType]int)

	var mismatches []MismatchDetail

	for k, g := range gtMap {
		supportByType[k.ftype]++
		if _, ok := detMap[k]; ok {
			tpByType[k.ftype]++
		} else {
			fnByType[k.ftype]++
			mismatches = append(mismatches, MismatchDetail{
				Kind:   "false_negative",
				RunID:  g.RunID,
				Step:   g.Step,
				Tool:   g.Tool,
				Type:   g.Type,
				Detail: g.Description,
			})
		}
	}

	for k, d := range detMap {
		if _, ok := gtMap[k]; !ok {
			fpByType[k.ftype]++
			mismatches = append(mismatches, MismatchDetail{
				Kind:   "false_positive",
				RunID:  d.RunID,
				Step:   d.Step,
				Tool:   d.Tool,
				Type:   d.Type,
				Detail: d.Explanation,
			})
		}
	}

	sort.Slice(mismatches, func(i, j int) bool {
		if mismatches[i].RunID != mismatches[j].RunID {
			return mismatches[i].RunID < mismatches[j].RunID
		}
		if mismatches[i].Step != mismatches[j].Step {
			return mismatches[i].Step < mismatches[j].Step
		}
		return mismatches[i].Type < mismatches[j].Type
	})

	types := classifier.AllFailureTypes()
	perType := make([]TypeEvaluation, 0, len(types))
	var totalTP, totalFP, totalFN int
	var sumF1 float64
	activeTypes := 0

	for _, ft := range types {
		tp := tpByType[ft]
		fp := fpByType[ft]
		fn := fnByType[ft]
		sup := supportByType[ft]

		prec := safeDiv(float64(tp), float64(tp+fp))
		rec := safeDiv(float64(tp), float64(tp+fn))
		f1 := safeDiv(2*prec*rec, prec+rec)

		if sup > 0 || tp+fp > 0 {
			sumF1 += f1
			activeTypes++
		}

		totalTP += tp
		totalFP += fp
		totalFN += fn

		perType = append(perType, TypeEvaluation{
			Type:      ft,
			TP:        tp,
			FP:        fp,
			FN:        fn,
			Support:   sup,
			Precision: prec,
			Recall:    rec,
			F1:        f1,
		})
	}

	overallPrec := safeDiv(float64(totalTP), float64(totalTP+totalFP))
	overallRec := safeDiv(float64(totalTP), float64(totalTP+totalFN))
	microF1 := safeDiv(2*overallPrec*overallRec, overallPrec+overallRec)
	macroF1 := safeDiv(sumF1, float64(activeTypes))

	return &EvaluationReport{
		Synthetic:        synthetic,
		Notice:           notice,
		TotalGroundTruth: len(gtMap),
		TotalDetected:    len(detMap),
		Overall: OverallMetrics{
			TP:        totalTP,
			FP:        totalFP,
			FN:        totalFN,
			Precision: overallPrec,
			Recall:    overallRec,
			MicroF1:   microF1,
			MacroF1:   macroF1,
		},
		PerType:    perType,
		Mismatches: mismatches,
	}
}

func safeDiv(num, den float64) float64 {
	if den == 0 {
		return 0
	}
	return num / den
}

// WriteEvaluationTerminal renders precision, recall, F1, and TP/FP/FN counts to w.
func WriteEvaluationTerminal(w io.Writer, eval *EvaluationReport) error {
	if eval == nil {
		return nil
	}

	fmt.Fprintln(w, "CLASSIFIER ACCURACY EVALUATION")
	fmt.Fprintln(w, "========================================================================")
	if eval.Notice != "" {
		fmt.Fprintf(w, "Notice: %s\n\n", eval.Notice)
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "FAILURE TYPE\tSUPPORT\tTP\tFP\tFN\tPRECISION\tRECALL\tF1")
	for _, row := range eval.PerType {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%.4f\t%.4f\t%.4f\n",
			row.Type, row.Support, row.TP, row.FP, row.FN, row.Precision, row.Recall, row.F1)
	}
	fmt.Fprintf(tw, "OVERALL (MICRO)\t%d\t%d\t%d\t%d\t%.4f\t%.4f\t%.4f\n",
		eval.TotalGroundTruth, eval.Overall.TP, eval.Overall.FP, eval.Overall.FN,
		eval.Overall.Precision, eval.Overall.Recall, eval.Overall.MicroF1)
	if err := tw.Flush(); err != nil {
		return err
	}

	fmt.Fprintf(w, "\nMacro F1: %.4f | Total Ground Truth: %d | Total Detected: %d\n",
		eval.Overall.MacroF1, eval.TotalGroundTruth, eval.TotalDetected)

	if len(eval.Mismatches) > 0 {
		fmt.Fprintf(w, "\nMismatches (%d):\n", len(eval.Mismatches))
		for _, m := range eval.Mismatches {
			fmt.Fprintf(w, "- [%s] run=%s step=%d type=%s tool=%s (%s)\n",
				m.Kind, m.RunID, m.Step, m.Type, m.Tool, m.Detail)
		}
	}

	return nil
}

// WriteEvaluationJSON exports the EvaluationReport as indented JSON.
func WriteEvaluationJSON(w io.Writer, eval *EvaluationReport) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(eval)
}
