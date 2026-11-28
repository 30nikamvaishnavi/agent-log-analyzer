package generator

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"

	"agent-log-analyzer/internal/classifier"
	"agent-log-analyzer/internal/model"
)

// Options configures synthetic JSONL log and ground-truth generation.
type Options struct {
	Runs               int
	Seed               int64
	TimeoutThresholdMS int64
}

// DefaultOptions returns deterministic generation defaults.
func DefaultOptions() Options {
	return Options{
		Runs:               100,
		Seed:               42,
		TimeoutThresholdMS: 5000,
	}
}

// GroundTruthFailure identifies a single injected failure at its exact step and type.
type GroundTruthFailure struct {
	RunID       string                 `json:"run_id"`
	Step        int                    `json:"step"`
	Tool        string                 `json:"tool"`
	Type        classifier.FailureType `json:"type"`
	Description string                 `json:"description"`
}

// GroundTruthDataset stores all injected failures and synthetic provenance metadata.
type GroundTruthDataset struct {
	Synthetic  bool                 `json:"synthetic"`
	Notice     string               `json:"notice"`
	Seed       int64                `json:"seed"`
	TotalRuns  int                  `json:"total_runs"`
	TotalSteps int                  `json:"total_steps"`
	Failures   []GroundTruthFailure `json:"failures"`
}

// GenerateResult holds generated log entries and matching ground truth in memory.
type GenerateResult struct {
	Entries     []model.LogEntry
	GroundTruth GroundTruthDataset
}

// Generate creates deterministic synthetic agent execution logs and matching ground truth.
// Every log entry is explicitly tagged with "synthetic": true.
func Generate(opts Options) *GenerateResult {
	if opts.Runs <= 0 {
		opts.Runs = 100
	}
	if opts.TimeoutThresholdMS <= 0 {
		opts.TimeoutThresholdMS = 5000
	}

	rng := rand.New(rand.NewPCG(uint64(opts.Seed), uint64(opts.Seed)^0x9e3779b97f4a7c15))

	var entries []model.LogEntry
	var gtFailures []GroundTruthFailure

	cities := []string{"Seattle", "Tokyo", "Berlin", "Toronto", "Austin", "Zurich", "Boston", "Denver"}
	skus := []string{"SKU-104", "SKU-209", "SKU-318", "SKU-442", "SKU-580"}
	routes := [][2]string{{"Warehouse-A", "Hub-North"}, {"Port-East", "Depot-7"}, {"Plant-2", "Zone-C"}}

	allModes := classifier.AllFailureTypes()

	for i := 1; i <= opts.Runs; i++ {
		runID := fmt.Sprintf("synth-run-%04d", i)
		city := cities[rng.IntN(len(cities))]
		sku := skus[rng.IntN(len(skus))]
		route := routes[rng.IntN(len(routes))]

		// Scenario distribution:
		// ~35% clean runs, ~50% single failure mode (cycling evenly across all 7),
		// ~15% multi-failure runs combining 2 distinct modes.
		roll := rng.IntN(100)
		var scenario string
		var primaryMode classifier.FailureType
		if i <= len(allModes) {
			// Ensure every single failure mode appears at least once even for small --runs values.
			scenario = "single"
			primaryMode = allModes[i-1]
		} else if roll < 35 {
			scenario = "clean"
		} else if roll < 85 {
			scenario = "single"
			primaryMode = allModes[rng.IntN(len(allModes))]
		} else {
			scenario = "multi"
		}

		stepNum := 1
		var groundedFacts []string
		var groundedVal float64

		// Step 1: initial healthy lookup in most scenarios to create multi-step traces.
		if scenario == "clean" || scenario == "multi" || primaryMode == classifier.FailurePrematureStop || primaryMode == classifier.FailureUngroundedNumber {
			tempC := 12 + rng.IntN(18)
			groundedVal = float64(tempC)
			groundedFacts = append(groundedFacts, fmt.Sprintf("weather_lookup returned %d celsius in %s", tempC, city))
			entries = append(entries, model.LogEntry{
				RunID:     runID,
				Step:      stepNum,
				Tool:      "weather_lookup",
				Input:     mustJSON(map[string]any{"city": city, "unit": "celsius", "synthetic": true}),
				Output:    mustJSON(map[string]any{"city": city, "temp": tempC, "unit": "celsius"}),
				LatencyMS: int64(45 + rng.IntN(140)),
				Status:    model.StatusOK,
				Synthetic: true,
			})
			stepNum++
		}

		switch scenario {
		case "clean":
			stock := 15 + rng.IntN(80)
			price := float64(20+rng.IntN(150)) + 0.5
			entries = append(entries, model.LogEntry{
				RunID:     runID,
				Step:      stepNum,
				Tool:      "inventory_check",
				Input:     mustJSON(map[string]any{"sku": sku, "warehouse": "central"}),
				Output:    mustJSON(map[string]any{"sku": sku, "stock": stock, "unit_price_usd": price}),
				LatencyMS: int64(30 + rng.IntN(90)),
				Status:    model.StatusOK,
				Synthetic: true,
			})
			stepNum++

			entries = append(entries, model.LogEntry{
				RunID:     runID,
				Step:      stepNum,
				Tool:      model.FinalAnswerTool,
				Input:     mustJSON(map[string]any{"summary_request": true}),
				Output:    mustJSON(fmt.Sprintf("[SYNTHETIC] Temperature in %s is %.0f celsius; inventory has %d units at $%.2f.", city, groundedVal, stock, price)),
				LatencyMS: int64(15 + rng.IntN(30)),
				Status:    model.StatusFinal,
				Synthetic: true,
			})

		case "single":
			switch primaryMode {
			case classifier.FailureToolTimeout:
				latency := opts.TimeoutThresholdMS + int64(300+rng.IntN(2500))
				tool := "database_query"
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      tool,
					Input:     mustJSON(map[string]any{"query": "SELECT * FROM shipments", "city": city}),
					Error:     fmt.Sprintf("query timed out after %dms", latency),
					LatencyMS: latency,
					Status:    model.StatusTimeout,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        tool,
					Type:        classifier.FailureToolTimeout,
					Description: "Injected synthetic database timeout",
				})
				stepNum++
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      model.FinalAnswerTool,
					Output:    mustJSON("[SYNTHETIC] Unable to retrieve shipment metrics because the database request timed out."),
					LatencyMS: 14,
					Status:    model.StatusFinal,
					Synthetic: true,
				})

			case classifier.FailureToolError:
				tool := "pricing_api"
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      tool,
					Input:     mustJSON(map[string]any{"sku": sku, "currency": "USD"}),
					Error:     "upstream HTTP 503 service unavailable",
					LatencyMS: int64(90 + rng.IntN(160)),
					Status:    model.StatusError,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        tool,
					Type:        classifier.FailureToolError,
					Description: "Injected synthetic upstream 503 tool error",
				})
				stepNum++
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      model.FinalAnswerTool,
					Output:    mustJSON("[SYNTHETIC] Pricing service returned an upstream error; please retry shortly."),
					LatencyMS: 12,
					Status:    model.StatusFinal,
					Synthetic: true,
				})

			case classifier.FailureInvalidArguments:
				tool := "inventory_check"
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      tool,
					Input:     mustJSON(map[string]any{"quantity": -5}),
					Output:    mustJSON(map[string]any{"code": "INVALID_ARGUMENT", "invalid_fields": []string{"sku", "quantity"}}),
					Error:     "validation failed: missing required parameter sku and quantity cannot be negative",
					LatencyMS: 18,
					Status:    model.StatusError,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        tool,
					Type:        classifier.FailureInvalidArguments,
					Description: "Injected synthetic structured invalid_arguments failure",
				})
				stepNum++
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      model.FinalAnswerTool,
					Output:    mustJSON("[SYNTHETIC] Inventory check could not proceed due to invalid arguments."),
					LatencyMS: 11,
					Status:    model.StatusFinal,
					Synthetic: true,
				})

			case classifier.FailureRepeatedCallLoop:
				tool := "database_query"
				repeatCount := 3 + rng.IntN(2)
				payload := map[string]any{"table": "orders", "sku": sku}
				for c := 0; c < repeatCount; c++ {
					entries = append(entries, model.LogEntry{
						RunID:     runID,
						Step:      stepNum,
						Tool:      tool,
						Input:     mustJSON(payload),
						Output:    mustJSON(map[string]any{"rows": 0, "status": "empty"}),
						LatencyMS: int64(25 + rng.IntN(40)),
						Status:    model.StatusOK,
						Synthetic: true,
					})
					if c == 2 {
						gtFailures = append(gtFailures, GroundTruthFailure{
							RunID:       runID,
							Step:        stepNum,
							Tool:        tool,
							Type:        classifier.FailureRepeatedCallLoop,
							Description: fmt.Sprintf("Injected synthetic repeated_call_loop (%d identical calls)", repeatCount),
						})
					}
					stepNum++
				}
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      model.FinalAnswerTool,
					Output:    mustJSON("[SYNTHETIC] No matching order rows were returned after multiple lookups."),
					LatencyMS: 15,
					Status:    model.StatusFinal,
					Synthetic: true,
				})

			case classifier.FailurePrematureStop:
				tool := "distance_calc"
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      tool,
					Input:     mustJSON(map[string]any{"from": route[0], "to": route[1], "unit": "kilometers"}),
					Output:    mustJSON(map[string]any{"distance": 18.5, "unit": "kilometers"}),
					LatencyMS: 64,
					Status:    model.StatusOK,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        tool,
					Type:        classifier.FailurePrematureStop,
					Description: "Injected synthetic premature_stop (run halted without final_answer)",
				})

			case classifier.FailureUngroundedNumber:
				fabricated := 842 + rng.IntN(150)
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      model.FinalAnswerTool,
					Output:    mustJSON(fmt.Sprintf("[SYNTHETIC] %s is %.0f celsius and has %d active distribution centers.", city, groundedVal, fabricated)),
					LatencyMS: 19,
					Status:    model.StatusFinal,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        model.FinalAnswerTool,
					Type:        classifier.FailureUngroundedNumber,
					Description: fmt.Sprintf("Injected synthetic ungrounded_number claim (%d)", fabricated),
				})

			case classifier.FailureUnitMismatch:
				tool := "distance_calc"
				// Alternate among supported unit mismatch pairs (meters/km, celsius/fahrenheit, kg/g, seconds/minutes).
				pairIdx := rng.IntN(4)
				var inObj, outObj map[string]any
				switch pairIdx {
				case 0:
					inObj = map[string]any{"from": route[0], "to": route[1], "unit": "meters"}
					outObj = map[string]any{"distance": 14.2, "unit": "kilometers"}
				case 1:
					tool = "weather_lookup"
					inObj = map[string]any{"city": city, "unit": "celsius"}
					outObj = map[string]any{"temp": 74, "unit": "fahrenheit"}
				case 2:
					tool = "inventory_check"
					inObj = map[string]any{"sku": sku, "unit": "kilograms"}
					outObj = map[string]any{"weight": 4200, "unit": "grams"}
				default:
					tool = "metrics_fetch"
					inObj = map[string]any{"metric": "p95_duration", "unit": "seconds"}
					outObj = map[string]any{"duration": 2.5, "unit": "minutes"}
				}
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      tool,
					Input:     mustJSON(inObj),
					Output:    mustJSON(outObj),
					LatencyMS: int64(40 + rng.IntN(80)),
					Status:    model.StatusOK,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        tool,
					Type:        classifier.FailureUnitMismatch,
					Description: "Injected synthetic unit_mismatch between tool input and output",
				})
				stepNum++
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      model.FinalAnswerTool,
					Output:    mustJSON("[SYNTHETIC] Measurement retrieved from tool output."),
					LatencyMS: 10,
					Status:    model.StatusFinal,
					Synthetic: true,
				})
			}

		case "multi":
			// Combine two orthogonal failure modes in one run:
			// Variant A: unit_mismatch + ungrounded_number
			// Variant B: repeated_call_loop + premature_stop
			// Variant C: invalid_arguments + tool_timeout + premature_stop
			variant := rng.IntN(3)
			switch variant {
			case 0:
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      "distance_calc",
					Input:     mustJSON(map[string]any{"from": route[0], "to": route[1], "unit": "meters"}),
					Output:    mustJSON(map[string]any{"distance": 6.8, "unit": "kilometers"}),
					LatencyMS: 55,
					Status:    model.StatusOK,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        "distance_calc",
					Type:        classifier.FailureUnitMismatch,
					Description: "Injected synthetic unit_mismatch in multi-failure run",
				})
				stepNum++

				fabricated := 919 + rng.IntN(80)
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      model.FinalAnswerTool,
					Output:    mustJSON(fmt.Sprintf("[SYNTHETIC] Distance is 6.8 kilometers and temperature is %.0f celsius across %d depots.", groundedVal, fabricated)),
					LatencyMS: 16,
					Status:    model.StatusFinal,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        model.FinalAnswerTool,
					Type:        classifier.FailureUngroundedNumber,
					Description: "Injected synthetic ungrounded_number in multi-failure run",
				})

			case 1:
				payload := map[string]any{"sku": sku, "region": "us-west"}
				for c := 0; c < 3; c++ {
					entries = append(entries, model.LogEntry{
						RunID:     runID,
						Step:      stepNum,
						Tool:      "inventory_check",
						Input:     mustJSON(payload),
						Output:    mustJSON(map[string]any{"stock": 0}),
						LatencyMS: 38,
						Status:    model.StatusOK,
						Synthetic: true,
					})
					if c == 2 {
						gtFailures = append(gtFailures,
							GroundTruthFailure{
								RunID:       runID,
								Step:        stepNum,
								Tool:        "inventory_check",
								Type:        classifier.FailureRepeatedCallLoop,
								Description: "Injected synthetic repeated_call_loop in multi-failure run",
							},
							GroundTruthFailure{
								RunID:       runID,
								Step:        stepNum,
								Tool:        "inventory_check",
								Type:        classifier.FailurePrematureStop,
								Description: "Injected synthetic premature_stop in multi-failure run",
							},
						)
					}
					stepNum++
				}

			default:
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      "pricing_api",
					Input:     mustJSON(map[string]any{"sku": ""}),
					Error:     "invalid argument: sku must be a non-empty string",
					LatencyMS: 22,
					Status:    model.StatusError,
					Synthetic: true,
				})
				gtFailures = append(gtFailures, GroundTruthFailure{
					RunID:       runID,
					Step:        stepNum,
					Tool:        "pricing_api",
					Type:        classifier.FailureInvalidArguments,
					Description: "Injected synthetic invalid_arguments in multi-failure run",
				})
				stepNum++

				latency := opts.TimeoutThresholdMS + 800
				entries = append(entries, model.LogEntry{
					RunID:     runID,
					Step:      stepNum,
					Tool:      "database_query",
					Input:     mustJSON(map[string]any{"query": "SELECT * FROM pricing_fallback"}),
					Error:     "deadline exceeded waiting for replica",
					LatencyMS: latency,
					Status:    model.StatusTimeout,
					Synthetic: true,
				})
				gtFailures = append(gtFailures,
					GroundTruthFailure{
						RunID:       runID,
						Step:        stepNum,
						Tool:        "database_query",
						Type:        classifier.FailureToolTimeout,
						Description: "Injected synthetic tool_timeout in multi-failure run",
					},
					GroundTruthFailure{
						RunID:       runID,
						Step:        stepNum,
						Tool:        "database_query",
						Type:        classifier.FailurePrematureStop,
						Description: "Injected synthetic premature_stop in multi-failure run",
					},
				)
			}
		}

		_ = groundedFacts
	}

	return &GenerateResult{
		Entries: entries,
		GroundTruth: GroundTruthDataset{
			Synthetic:  true,
			Notice:     "SYNTHETIC DATA ONLY: Generated deterministically for testing and evaluation; does not reflect real-world production classifier performance.",
			Seed:       opts.Seed,
			TotalRuns:  opts.Runs,
			TotalSteps: len(entries),
			Failures:   gtFailures,
		},
	}
}

// WriteFiles writes the generated JSONL logs and ground truth JSON to disk.
func WriteFiles(res *GenerateResult, jsonlPath, groundTruthPath string) error {
	if err := os.MkdirAll(filepath.Dir(jsonlPath), 0o755); err != nil {
		return fmt.Errorf("create output dir for %s: %w", jsonlPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(groundTruthPath), 0o755); err != nil {
		return fmt.Errorf("create output dir for %s: %w", groundTruthPath, err)
	}

	lf, err := os.Create(jsonlPath)
	if err != nil {
		return fmt.Errorf("create %s: %w", jsonlPath, err)
	}
	if err := WriteJSONL(lf, res.Entries); err != nil {
		_ = lf.Close()
		return err
	}
	if err := lf.Close(); err != nil {
		return err
	}

	gf, err := os.Create(groundTruthPath)
	if err != nil {
		return fmt.Errorf("create %s: %w", groundTruthPath, err)
	}
	enc := json.NewEncoder(gf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(res.GroundTruth); err != nil {
		_ = gf.Close()
		return err
	}
	return gf.Close()
}

// WriteJSONL streams log entries as JSON Lines to w.
func WriteJSONL(w io.Writer, entries []model.LogEntry) error {
	enc := json.NewEncoder(w)
	for _, entry := range entries {
		if err := enc.Encode(entry); err != nil {
			return err
		}
	}
	return nil
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return json.RawMessage(b)
}
