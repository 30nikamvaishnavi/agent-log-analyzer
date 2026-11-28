export interface Failure {
  run_id: string;
  step: number;
  tool: string;
  type: string;
  rule: string;
  severity: string;
  explanation: string;
}

export interface CountSummary {
  name: string;
  count: number;
}

export interface RunSummary {
  run_id: string;
  total_steps: number;
  total_latency_ms: number;
  failure_count: number;
  failure_types?: string[];
  status: string;
}

export interface TimelineStep {
  step: number;
  tool: string;
  latency_ms: number;
  status: string;
  input_preview?: string;
  output_preview?: string;
  error?: string;
  failures?: Failure[];
}

export interface RunTimeline {
  run_id: string;
  total_steps: number;
  total_latency_ms: number;
  failure_count: number;
  status: string;
  steps: TimelineStep[];
}

export interface ParseError {
  file: string;
  line: number;
  message: string;
  raw?: string;
}

export interface AnalyzerReport {
  generated_at: string;
  input_files?: string[];
  timeout_threshold_ms: number;
  total_runs: number;
  total_steps: number;
  total_failures: number;
  failing_runs: number;
  parse_errors?: ParseError[];
  failures_by_type: Record<string, number>;
  failures_by_tool: Record<string, number>;
  type_summaries: CountSummary[];
  tool_summaries: CountSummary[];
  top_failing_runs: RunSummary[];
  run_timelines: RunTimeline[];
  all_failures: Failure[];
}

export interface TypeEvaluation {
  type: string;
  true_positives: number;
  false_positives: number;
  false_negatives: number;
  support: number;
  precision: number;
  recall: number;
  f1_score: number;
}

export interface OverallMetrics {
  true_positives: number;
  false_positives: number;
  false_negatives: number;
  precision: number;
  recall: number;
  micro_f1: number;
  macro_f1: number;
}

export interface MismatchDetail {
  kind: string;
  run_id: string;
  step: number;
  tool?: string;
  type: string;
  detail?: string;
}

export interface EvaluationReport {
  synthetic: boolean;
  notice?: string;
  total_ground_truth: number;
  total_detected: number;
  overall: OverallMetrics;
  per_type: TypeEvaluation[];
  mismatches?: MismatchDetail[];
}
