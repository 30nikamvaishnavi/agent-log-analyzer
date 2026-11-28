import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  BarChart3,
  CheckCircle2,
  Clock,
  Download,
  FileCode2,
  GitBranch,
  Play,
  RefreshCw,
  Search,
  ShieldCheck,
  Upload,
} from 'lucide-react';
import type { AnalyzerReport, EvaluationReport, Failure, RunTimeline, TimelineStep } from './types';

type NavSection = 'overview' | 'timelines' | 'evaluation' | 'ingest';
type RunFilter = 'all' | 'failing' | 'clean';

const SECTION_LABELS: Record<NavSection, string> = {
  overview: 'Overview',
  timelines: 'Run Timelines',
  evaluation: 'Accuracy Evaluation',
  ingest: 'Analyze & Generate',
};

const DEFAULT_JSONL_SAMPLE = `{"run_id":"custom-run-01","step":1,"tool":"weather_lookup","input":{"city":"Seattle","unit":"celsius"},"output":{"temp":14,"unit":"fahrenheit"},"latency_ms":95,"status":"ok"}
{"run_id":"custom-run-01","step":2,"tool":"database_query","input":{"sql":"SELECT * FROM routes"},"error":"context deadline exceeded","latency_ms":5600,"status":"timeout"}
{"run_id":"custom-run-01","step":3,"tool":"final_answer","output":"Seattle is 14 degrees across 99 stations.","latency_ms":14,"status":"final"}`;

function formatMs(ms: number): string {
  return `${ms.toLocaleString()} ms`;
}

function formatPct(val: number): string {
  return `${(val * 100).toFixed(1)}%`;
}

function statusTone(status: string): string {
  const s = status.toLowerCase();
  if (s === 'passed' || s === 'ok' || s === 'final') return 'text-emerald-400';
  if (s === 'timeout') return 'text-amber-400';
  return 'text-red-400';
}

export default function App() {
  const [section, setSection] = useState<NavSection>('overview');
  const [report, setReport] = useState<AnalyzerReport | null>(null);
  const [evaluation, setEvaluation] = useState<EvaluationReport | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [busy, setBusy] = useState<boolean>(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  // Run Timeline state
  const [runFilter, setRunFilter] = useState<RunFilter>('all');
  const [typeFilter, setTypeFilter] = useState<string>('all');
  const [searchQuery, setSearchQuery] = useState<string>('');
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [selectedFailure, setSelectedFailure] = useState<Failure | null>(null);

  // Ingest / Generator state
  const [jsonlInput, setJsonlInput] = useState<string>(DEFAULT_JSONL_SAMPLE);
  const [timeoutMs, setTimeoutMs] = useState<number>(5000);
  const [repeatThreshold, setRepeatThreshold] = useState<number>(3);
  const [genRuns, setGenRuns] = useState<number>(100);
  const [genSeed, setGenSeed] = useState<number>(42);
  const [datasetOrigin, setDatasetOrigin] = useState<'sample' | 'custom' | 'generated'>('sample');

  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const applyNewReport = useCallback((nextReport: AnalyzerReport, nextEval: EvaluationReport | null, origin: 'sample' | 'custom' | 'generated') => {
    setReport(nextReport);
    setEvaluation(nextEval);
    setDatasetOrigin(origin);
    const firstFailing = nextReport.run_timelines?.find((r) => r.failure_count > 0) || nextReport.run_timelines?.[0] || null;
    setSelectedRunId(firstFailing ? firstFailing.run_id : null);
    const firstFail = firstFailing?.steps.flatMap((s) => s.failures || [])[0] || nextReport.all_failures?.[0] || null;
    setSelectedFailure(firstFail);
  }, []);

  const loadSampleData = useCallback(async () => {
    setLoading(true);
    setErrorMsg(null);
    try {
      const res = await fetch('/api/sample-data');
      if (!res.ok) {
        throw new Error(`HTTP ${res.status}`);
      }
      const data = await res.json();
      applyNewReport(data.report, data.evaluation || null, 'sample');
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Failed to load sample dataset.');
    } finally {
      setLoading(false);
    }
  }, [applyNewReport]);

  useEffect(() => {
    loadSampleData();
  }, [loadSampleData]);

  const filteredRuns = useMemo(() => {
    if (!report?.run_timelines) return [];
    const q = searchQuery.trim().toLowerCase();
    return report.run_timelines.filter((run) => {
      if (runFilter === 'failing' && run.failure_count === 0) return false;
      if (runFilter === 'clean' && run.failure_count > 0) return false;
      if (typeFilter !== 'all') {
        const hasType = run.steps.some((st) => (st.failures || []).some((f) => f.type === typeFilter));
        if (!hasType) return false;
      }
      if (!q) return true;
      if (run.run_id.toLowerCase().includes(q)) return true;
      return run.steps.some(
        (st) =>
          st.tool.toLowerCase().includes(q) ||
          (st.failures || []).some((f) => f.type.toLowerCase().includes(q) || f.explanation.toLowerCase().includes(q)),
      );
    });
  }, [report, runFilter, typeFilter, searchQuery]);

  const activeRun: RunTimeline | null = useMemo(() => {
    if (filteredRuns.length === 0) return null;
    return filteredRuns.find((r) => r.run_id === selectedRunId) || filteredRuns[0];
  }, [filteredRuns, selectedRunId]);

  const handleSelectRun = (runId: string) => {
    setSelectedRunId(runId);
    const run = report?.run_timelines.find((r) => r.run_id === runId);
    const firstFail = run?.steps.flatMap((s) => s.failures || [])[0] || null;
    setSelectedFailure(firstFail);
  };

  const handleAnalyzeCustom = async () => {
    if (!jsonlInput.trim()) {
      setErrorMsg('Provide JSONL lines before analyzing.');
      return;
    }
    setBusy(true);
    setErrorMsg(null);
    try {
      const res = await fetch('/api/analyze', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ jsonl: jsonlInput, timeoutMs, repeatThreshold }),
      });
      if (!res.ok) {
        const errBody = await res.json().catch(() => ({}));
        throw new Error(errBody.error || `Analyze failed (${res.status})`);
      }
      const data = await res.json();
      applyNewReport(data.report, null, 'custom');
      setSection('overview');
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Analysis failed.');
    } finally {
      setBusy(false);
    }
  };

  const handleGenerateSynthetic = async () => {
    setBusy(true);
    setErrorMsg(null);
    try {
      const res = await fetch('/api/generate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ runs: genRuns, seed: genSeed, timeoutMs }),
      });
      if (!res.ok) {
        const errBody = await res.json().catch(() => ({}));
        throw new Error(errBody.error || `Generation failed (${res.status})`);
      }
      const data = await res.json();
      if (data.samplePreview) {
        setJsonlInput(data.samplePreview);
      }
      applyNewReport(data.report, data.evaluation || null, 'generated');
      setSection('overview');
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Synthetic generation failed.');
    } finally {
      setBusy(false);
    }
  };

  const handleFileUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setErrorMsg(null);
    const text = await file.text();
    if (file.name.toLowerCase().endsWith('.json')) {
      try {
        const parsed = JSON.parse(text);
        const candidate: AnalyzerReport = parsed.report || parsed;
        if (typeof candidate.total_runs !== 'number' || !Array.isArray(candidate.run_timelines)) {
          throw new Error('Uploaded JSON is not a valid agent-log-analyzer report.');
        }
        applyNewReport(candidate, parsed.evaluation || null, 'custom');
        setSection('overview');
      } catch (err) {
        setErrorMsg(err instanceof Error ? err.message : 'Failed to parse JSON report.');
      }
    } else {
      setJsonlInput(text);
      setSection('ingest');
    }
    e.target.value = '';
  };

  const handleDownloadJSON = () => {
    if (!report) return;
    const blob = new Blob([JSON.stringify(report, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = 'agent-log-report.json';
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleDownloadMarkdown = async () => {
    if (!report) return;
    setBusy(true);
    try {
      const res = await fetch('/api/export-markdown', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          useSample: datasetOrigin === 'sample',
          jsonl: jsonlInput,
          timeoutMs,
        }),
      });
      if (!res.ok) throw new Error('Markdown export failed');
      const data = await res.json();
      const blob = new Blob([data.markdown], { type: 'text/markdown' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = 'agent-log-report.md';
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Markdown export failed.');
    } finally {
      setBusy(false);
    }
  };

  const maxTypeCount = Math.max(1, ...(report?.type_summaries?.map((t) => t.count) || [1]));
  const maxToolCount = Math.max(1, ...(report?.tool_summaries?.map((t) => t.count) || [1]));

  return (
    <div className="min-h-screen bg-[#090D16] text-slate-100 flex flex-col lg:flex-row">
      {/* Sidebar Navigation */}
      <aside className="w-full lg:w-60 shrink-0 bg-[#111827] border-b lg:border-b-0 lg:border-r border-slate-800 flex flex-col justify-between p-4">
        <div className="space-y-6">
          <div className="px-2 py-1">
            <div className="text-base font-bold tracking-tight text-white whitespace-nowrap">
              agent-log-analyzer
            </div>
            <div className="text-xs text-slate-400 mt-1">
              Execution Trace Diagnostics
            </div>
          </div>

          <nav className="flex lg:flex-col gap-1 overflow-x-auto" aria-label="Primary navigation">
            {(
              [
                { id: 'overview', label: 'Overview', icon: BarChart3 },
                { id: 'timelines', label: 'Run Timelines', icon: GitBranch },
                { id: 'evaluation', label: 'Accuracy Evaluation', icon: ShieldCheck },
                { id: 'ingest', label: 'Analyze & Generate', icon: FileCode2 },
              ] as const
            ).map((item) => {
              const Icon = item.icon;
              const active = section === item.id;
              return (
                <button
                  key={item.id}
                  onClick={() => setSection(item.id)}
                  className={`flex items-center gap-2.5 px-3 py-2.5 rounded-md text-sm font-medium transition-colors whitespace-nowrap shrink-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-500 ${
                    active
                      ? 'bg-blue-600/15 text-blue-400'
                      : 'text-slate-400 hover:text-slate-100 hover:bg-slate-800/60'
                  }`}
                >
                  <Icon className="w-4 h-4 shrink-0" />
                  <span>{item.label}</span>
                </button>
              );
            })}
          </nav>
        </div>

        <div className="hidden lg:block pt-4 border-t border-slate-800 px-2 text-xs text-slate-400 space-y-1">
          <div>Engine: Go Rule Classifier</div>
          <div>
            Source: {datasetOrigin === 'sample' ? 'Synthetic Seed 42' : datasetOrigin === 'generated' ? `Synthetic Seed ${genSeed}` : 'Uploaded Input'}
          </div>
        </div>
      </aside>

      {/* Main Workspace */}
      <div className="flex-1 flex flex-col min-w-0">
        {/* Top Bar Contract: Breadcrumb left, single primary action right */}
        <header className="h-14 border-b border-slate-800 bg-[#111827] px-6 flex items-center justify-between gap-8 shrink-0">
          <div className="text-sm text-slate-400 whitespace-nowrap truncate">
            <span>Workspace</span>
            <span className="mx-2 text-slate-600">/</span>
            <span className="text-slate-100 font-semibold">{SECTION_LABELS[section]}</span>
          </div>

          <div className="flex items-center gap-3 shrink-0">
            <input
              ref={fileInputRef}
              type="file"
              accept=".jsonl,.json,.txt"
              onChange={handleFileUpload}
              className="hidden"
            />
            <button
              onClick={() => fileInputRef.current?.click()}
              className="inline-flex items-center gap-2 px-4 py-2 text-xs font-medium text-white bg-blue-600 hover:bg-blue-500 rounded-md transition-colors whitespace-nowrap shrink-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-400"
            >
              <Upload className="w-3.5 h-3.5" />
              <span>Upload JSONL / Report</span>
            </button>
          </div>
        </header>

        {/* Content Viewport */}
        <main className="flex-1 p-6 max-w-[1440px] w-full mx-auto space-y-6">
          {errorMsg && (
            <div className="border border-red-800/70 bg-red-950/30 rounded-lg px-4 py-3 flex items-center justify-between gap-4 text-sm text-red-200">
              <div className="flex items-center gap-2">
                <AlertTriangle className="w-4 h-4 text-red-400 shrink-0" />
                <span>{errorMsg}</span>
              </div>
              <button
                onClick={() => setErrorMsg(null)}
                className="text-xs text-red-300 hover:text-white underline whitespace-nowrap"
              >
                Dismiss
              </button>
            </div>
          )}

          {loading ? (
            <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4">
              {[0, 1, 2, 3].map((idx) => (
                <div key={idx} className="h-24 rounded-lg border border-slate-800 bg-[#111827] animate-pulse" />
              ))}
            </div>
          ) : !report ? (
            <div className="border border-slate-800 bg-[#111827] rounded-lg p-10 text-center space-y-4">
              <p className="text-slate-300">No execution report loaded.</p>
              <button
                onClick={loadSampleData}
                className="px-4 py-2 text-sm font-medium bg-blue-600 hover:bg-blue-500 text-white rounded-md"
              >
                Load Synthetic Sample Dataset
              </button>
            </div>
          ) : (
            <>
              {/* OVERVIEW SECTION */}
              {section === 'overview' && (
                <div className="space-y-6">
                  {/* Context Metadata Strip & Export Controls */}
                  <div className="flex flex-wrap items-center justify-between gap-4">
                    <div className="text-xs text-slate-400 flex flex-wrap items-center gap-2">
                      <span>{report.total_runs} runs analyzed</span>
                      <span aria-hidden="true">·</span>
                      <span>{report.total_steps} execution steps</span>
                      <span aria-hidden="true">·</span>
                      <span>{formatMs(report.timeout_threshold_ms)} timeout threshold</span>
                      <span aria-hidden="true">·</span>
                      <span>{report.parse_errors?.length || 0} parse errors</span>
                    </div>

                    <div className="flex items-center gap-2">
                      <button
                        onClick={loadSampleData}
                        disabled={busy}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium border border-slate-700 hover:border-slate-600 text-slate-200 rounded-md transition-colors whitespace-nowrap"
                      >
                        <RefreshCw className="w-3.5 h-3.5" />
                        <span>Reset Sample</span>
                      </button>
                      <button
                        onClick={handleDownloadJSON}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium border border-slate-700 hover:border-slate-600 text-slate-200 rounded-md transition-colors whitespace-nowrap"
                      >
                        <Download className="w-3.5 h-3.5" />
                        <span>Export JSON</span>
                      </button>
                      <button
                        onClick={handleDownloadMarkdown}
                        disabled={busy}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium border border-slate-700 hover:border-slate-600 text-slate-200 rounded-md transition-colors whitespace-nowrap"
                      >
                        <Download className="w-3.5 h-3.5" />
                        <span>Export Markdown</span>
                      </button>
                    </div>
                  </div>

                  {/* KPI Row */}
                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
                    <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                      <div className="text-xs text-slate-400">Total Runs</div>
                      <div className="mt-2 text-3xl font-bold font-mono tabular-nums text-white">
                        {report.total_runs}
                      </div>
                      <div className="mt-1 text-xs text-slate-400">
                        {report.total_runs - report.failing_runs} clean runs
                      </div>
                    </div>

                    <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                      <div className="text-xs text-slate-400">Total Steps</div>
                      <div className="mt-2 text-3xl font-bold font-mono tabular-nums text-white">
                        {report.total_steps}
                      </div>
                      <div className="mt-1 text-xs text-slate-400">
                        Avg {(report.total_runs ? report.total_steps / report.total_runs : 0).toFixed(1)} steps per run
                      </div>
                    </div>

                    <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                      <div className="text-xs text-slate-400">Detected Failures</div>
                      <div className="mt-2 text-3xl font-bold font-mono tabular-nums text-red-400">
                        {report.total_failures}
                      </div>
                      <div className="mt-1 text-xs text-slate-400">
                        Across {report.type_summaries.length} failure modes
                      </div>
                    </div>

                    <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                      <div className="text-xs text-slate-400">Failing Runs</div>
                      <div className="mt-2 text-3xl font-bold font-mono tabular-nums text-amber-400">
                        {report.failing_runs}
                      </div>
                      <div className="mt-1 text-xs text-slate-400">
                        {report.total_runs ? ((report.failing_runs / report.total_runs) * 100).toFixed(1) : '0.0'}% failure rate
                      </div>
                    </div>
                  </div>

                  {/* Charts Row */}
                  <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
                    <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                      <div className="flex items-center justify-between mb-4">
                        <h2 className="text-sm font-semibold text-white">Failure Distribution by Rule</h2>
                        <span className="text-xs text-slate-400">Click bar to inspect runs</span>
                      </div>
                      {report.type_summaries.length === 0 ? (
                        <p className="text-sm text-slate-400 py-6">No failures detected in this dataset.</p>
                      ) : (
                        <div className="space-y-3">
                          {report.type_summaries.map((item) => {
                            const widthPct = Math.max(4, Math.round((item.count / maxTypeCount) * 100));
                            const sharePct = report.total_failures
                              ? ((item.count / report.total_failures) * 100).toFixed(1)
                              : '0.0';
                            return (
                              <button
                                key={item.name}
                                onClick={() => {
                                  setTypeFilter(item.name);
                                  setRunFilter('failing');
                                  setSection('timelines');
                                }}
                                className="w-full text-left group focus-visible:outline-none"
                              >
                                <div className="flex items-center justify-between text-xs mb-1">
                                  <span className="font-mono text-slate-200 group-hover:text-blue-400 transition-colors">
                                    {item.name}
                                  </span>
                                  <span className="font-mono tabular-nums text-slate-400">
                                    {item.count} ({sharePct}%)
                                  </span>
                                </div>
                                <div className="h-2 bg-slate-800 rounded overflow-hidden">
                                  <div
                                    className="h-full bg-blue-500 group-hover:bg-blue-400 transition-colors"
                                    style={{ width: `${widthPct}%` }}
                                  />
                                </div>
                              </button>
                            );
                          })}
                        </div>
                      )}
                    </div>

                    <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                      <div className="flex items-center justify-between mb-4">
                        <h2 className="text-sm font-semibold text-white">Failures by Tool</h2>
                        <span className="text-xs text-slate-400">{report.tool_summaries.length} tools affected</span>
                      </div>
                      {report.tool_summaries.length === 0 ? (
                        <p className="text-sm text-slate-400 py-6">No tool failures detected.</p>
                      ) : (
                        <div className="space-y-3">
                          {report.tool_summaries.map((item) => {
                            const widthPct = Math.max(4, Math.round((item.count / maxToolCount) * 100));
                            return (
                              <div key={item.name}>
                                <div className="flex items-center justify-between text-xs mb-1">
                                  <span className="font-mono text-slate-200">{item.name}</span>
                                  <span className="font-mono tabular-nums text-slate-400">{item.count}</span>
                                </div>
                                <div className="h-2 bg-slate-800 rounded overflow-hidden">
                                  <div className="h-full bg-amber-500/90" style={{ width: `${widthPct}%` }} />
                                </div>
                              </div>
                            );
                          })}
                        </div>
                      )}
                    </div>
                  </div>

                  {/* Top Failing Runs Table */}
                  <div className="border border-slate-800 bg-[#111827] rounded-lg overflow-hidden">
                    <div className="px-5 py-4 border-b border-slate-800 flex items-center justify-between">
                      <h2 className="text-sm font-semibold text-white">Top Failing Runs</h2>
                      <button
                        onClick={() => {
                          setRunFilter('all');
                          setTypeFilter('all');
                          setSection('timelines');
                        }}
                        className="text-xs text-blue-400 hover:text-blue-300"
                      >
                        Browse All Runs
                      </button>
                    </div>
                    {report.top_failing_runs.length === 0 ? (
                      <div className="p-6 text-sm text-slate-400">All runs passed without detected failures.</div>
                    ) : (
                      <div className="overflow-x-auto">
                        <table className="w-full text-left border-collapse text-sm">
                          <thead>
                            <tr className="border-b border-slate-800 text-xs text-slate-400">
                              <th className="py-3 px-5 font-medium">Run ID</th>
                              <th className="py-3 px-4 font-medium text-right">Steps</th>
                              <th className="py-3 px-4 font-medium text-right">Total Latency</th>
                              <th className="py-3 px-4 font-medium text-right">Failures</th>
                              <th className="py-3 px-5 font-medium">Detected Failure Modes</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y divide-slate-800/70">
                            {report.top_failing_runs.map((run) => (
                              <tr
                                key={run.run_id}
                                onClick={() => {
                                  handleSelectRun(run.run_id);
                                  setSection('timelines');
                                }}
                                className="hover:bg-slate-800/40 cursor-pointer transition-colors"
                              >
                                <td className="py-3 px-5 font-mono text-xs text-blue-400">{run.run_id}</td>
                                <td className="py-3 px-4 font-mono tabular-nums text-right text-slate-200">
                                  {run.total_steps}
                                </td>
                                <td className="py-3 px-4 font-mono tabular-nums text-right text-slate-300">
                                  {formatMs(run.total_latency_ms)}
                                </td>
                                <td className="py-3 px-4 font-mono tabular-nums text-right text-red-400 font-semibold">
                                  {run.failure_count}
                                </td>
                                <td className="py-3 px-5 font-mono text-xs text-slate-300">
                                  {(run.failure_types || []).join(' · ')}
                                </td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    )}
                  </div>
                </div>
              )}

              {/* RUN TIMELINES & FAILURE DETAIL PANEL */}
              {section === 'timelines' && (
                <div className="grid grid-cols-1 lg:grid-cols-12 gap-5 items-start">
                  {/* Run Selector Column */}
                  <div className="lg:col-span-4 border border-slate-800 bg-[#111827] rounded-lg p-4 space-y-3">
                    <div className="flex items-center justify-between">
                      <h2 className="text-sm font-semibold text-white">Execution Runs</h2>
                      <span className="text-xs font-mono tabular-nums text-slate-400">
                        {filteredRuns.length} shown
                      </span>
                    </div>

                    <div className="relative">
                      <Search className="w-4 h-4 text-slate-500 absolute left-3 top-2.5" />
                      <input
                        type="search"
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                        placeholder="Search run_id, tool, or failure..."
                        className="w-full bg-[#090D16] border border-slate-800 rounded-md pl-9 pr-3 py-2 text-xs text-slate-100 placeholder-slate-500 focus:outline-none focus:border-blue-500"
                      />
                    </div>

                    {/* Interactive Filter Tabs */}
                    <div className="flex items-center gap-1 p-1 bg-[#090D16] border border-slate-800 rounded-md">
                      {(
                        [
                          { id: 'all', label: 'All' },
                          { id: 'failing', label: 'Failing' },
                          { id: 'clean', label: 'Clean' },
                        ] as const
                      ).map((tab) => (
                        <button
                          key={tab.id}
                          onClick={() => setRunFilter(tab.id)}
                          className={`flex-1 py-1.5 text-xs font-medium rounded transition-colors ${
                            runFilter === tab.id
                              ? 'bg-slate-800 text-white'
                              : 'text-slate-400 hover:text-slate-200'
                          }`}
                        >
                          {tab.label}
                        </button>
                      ))}
                    </div>

                    <select
                      value={typeFilter}
                      onChange={(e) => setTypeFilter(e.target.value)}
                      aria-label="Filter by failure type"
                      className="w-full bg-[#090D16] border border-slate-800 rounded-md px-3 py-2 text-xs text-slate-200 focus:outline-none focus:border-blue-500"
                    >
                      <option value="all">All Failure Types</option>
                      {report.type_summaries.map((t) => (
                        <option key={t.name} value={t.name}>
                          {t.name} ({t.count})
                        </option>
                      ))}
                    </select>

                    <div className="divide-y divide-slate-800/70 max-h-[540px] overflow-y-auto border-t border-slate-800">
                      {filteredRuns.length === 0 ? (
                        <div className="py-8 text-center text-xs text-slate-400">No runs match the current filter.</div>
                      ) : (
                        filteredRuns.map((run) => {
                          const isSelected = activeRun?.run_id === run.run_id;
                          return (
                            <button
                              key={run.run_id}
                              onClick={() => handleSelectRun(run.run_id)}
                              className={`w-full text-left py-2.5 px-2.5 flex items-center justify-between gap-2 transition-colors ${
                                isSelected ? 'bg-blue-600/15' : 'hover:bg-slate-800/40'
                              }`}
                            >
                              <div className="min-w-0">
                                <div className="font-mono text-xs text-slate-100 truncate">{run.run_id}</div>
                                <div className="text-[11px] text-slate-400 font-mono tabular-nums mt-0.5">
                                  {run.total_steps} steps · {formatMs(run.total_latency_ms)}
                                </div>
                              </div>
                              <div className="text-right shrink-0">
                                {run.failure_count > 0 ? (
                                  <span className="text-xs font-mono tabular-nums text-red-400 font-medium">
                                    {run.failure_count} FAIL
                                  </span>
                                ) : (
                                  <span className="text-xs font-mono text-emerald-400">PASS</span>
                                )}
                              </div>
                            </button>
                          );
                        })
                      )}
                    </div>
                  </div>

                  {/* Execution Timeline + Failure Detail Panel */}
                  <div className="lg:col-span-8 space-y-5">
                    {!activeRun ? (
                      <div className="border border-slate-800 bg-[#111827] rounded-lg p-8 text-sm text-slate-400">
                        Select a run from the left list to inspect its execution timeline.
                      </div>
                    ) : (
                      <>
                        <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                          <div className="flex flex-wrap items-center justify-between gap-4 pb-4 border-b border-slate-800">
                            <div>
                              <h2 className="text-base font-semibold font-mono text-white">{activeRun.run_id}</h2>
                              <div className="text-xs text-slate-400 mt-1 flex items-center gap-2 font-mono tabular-nums">
                                <span>{activeRun.total_steps} steps</span>
                                <span aria-hidden="true">·</span>
                                <span>{formatMs(activeRun.total_latency_ms)} total latency</span>
                                <span aria-hidden="true">·</span>
                                <span className={activeRun.failure_count > 0 ? 'text-red-400' : 'text-emerald-400'}>
                                  {activeRun.failure_count > 0 ? `${activeRun.failure_count} failure(s)` : 'PASSED'}
                                </span>
                              </div>
                            </div>
                          </div>

                          <div className="divide-y divide-slate-800/80 mt-2">
                            {activeRun.steps.map((st: TimelineStep) => {
                              const hasFailures = (st.failures?.length || 0) > 0;
                              return (
                                <div key={`${activeRun.run_id}-${st.step}`} className="py-4 space-y-2">
                                  <div className="flex flex-wrap items-center justify-between gap-3">
                                    <div className="flex items-center gap-3">
                                      <span className="font-mono tabular-nums text-xs text-slate-400 w-14">
                                        Step {st.step}
                                      </span>
                                      <span className="font-mono text-sm font-medium text-white">
                                        {st.tool || 'final_answer'}
                                      </span>
                                    </div>
                                    <div className="flex items-center gap-3 text-xs font-mono tabular-nums">
                                      <span className="text-slate-400 flex items-center gap-1">
                                        <Clock className="w-3.5 h-3.5" />
                                        {formatMs(st.latency_ms)}
                                      </span>
                                      <span className={`uppercase font-semibold ${statusTone(st.status)}`}>
                                        {st.status}
                                      </span>
                                    </div>
                                  </div>

                                  <div className="pl-0 sm:pl-[68px] space-y-1.5 text-xs font-mono">
                                    {st.input_preview && (
                                      <div className="text-slate-400 break-all">
                                        <span className="text-slate-500">in: </span>
                                        {st.input_preview}
                                      </div>
                                    )}
                                    {st.output_preview && (
                                      <div className="text-slate-300 break-all">
                                        <span className="text-slate-500">out: </span>
                                        {st.output_preview}
                                      </div>
                                    )}
                                    {st.error && (
                                      <div className="text-red-300 break-all">
                                        <span className="text-red-500">err: </span>
                                        {st.error}
                                      </div>
                                    )}
                                  </div>

                                  {hasFailures && (
                                    <div className="pl-0 sm:pl-[68px] pt-2 space-y-1.5">
                                      {st.failures!.map((f, idx) => {
                                        const isFocused =
                                          selectedFailure?.run_id === f.run_id &&
                                          selectedFailure?.step === f.step &&
                                          selectedFailure?.type === f.type;
                                        return (
                                          <button
                                            key={`${f.type}-${idx}`}
                                            onClick={() => setSelectedFailure(f)}
                                            className={`w-full text-left px-3 py-2 rounded border text-xs transition-colors ${
                                              isFocused
                                                ? 'border-red-500/80 bg-red-950/40 text-red-100'
                                                : 'border-red-900/50 bg-red-950/20 text-red-200 hover:border-red-700/70'
                                            }`}
                                          >
                                            <div className="flex items-center justify-between gap-2">
                                              <span className="font-mono font-semibold text-red-300">{f.type}</span>
                                              <span className="font-mono text-[11px] text-red-400 uppercase">
                                                Severity: {f.severity}
                                              </span>
                                            </div>
                                            <div className="mt-1 text-slate-200">{f.explanation}</div>
                                          </button>
                                        );
                                      })}
                                    </div>
                                  )}
                                </div>
                              );
                            })}
                          </div>
                        </div>

                        {/* Failure Detail Panel */}
                        <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                          <h3 className="text-sm font-semibold text-white mb-3">Failure Detail Panel</h3>
                          {!selectedFailure ? (
                            <div className="flex items-center gap-2 text-xs text-slate-400">
                              <CheckCircle2 className="w-4 h-4 text-emerald-400" />
                              <span>No failure selected for this run. Click any detected failure row above to inspect rule metadata.</span>
                            </div>
                          ) : (
                            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 text-xs">
                              <div>
                                <div className="text-slate-400">Failure Type</div>
                                <div className="font-mono text-sm font-semibold text-red-400 mt-1">
                                  {selectedFailure.type}
                                </div>
                              </div>
                              <div>
                                <div className="text-slate-400">Rule &amp; Severity</div>
                                <div className="font-mono text-slate-200 mt-1">
                                  {selectedFailure.rule} · {selectedFailure.severity.toUpperCase()}
                                </div>
                              </div>
                              <div>
                                <div className="text-slate-400">Location</div>
                                <div className="font-mono text-slate-200 mt-1">
                                  {selectedFailure.run_id} · step {selectedFailure.step} · {selectedFailure.tool || 'final_answer'}
                                </div>
                              </div>
                              <div>
                                <div className="text-slate-400">Explanation</div>
                                <div className="text-slate-200 mt-1 leading-relaxed">{selectedFailure.explanation}</div>
                              </div>
                            </div>
                          )}
                        </div>
                      </>
                    )}
                  </div>
                </div>
              )}

              {/* PRECISION / RECALL EVALUATION SECTION */}
              {section === 'evaluation' && (
                <div className="space-y-6">
                  {!evaluation ? (
                    <div className="border border-slate-800 bg-[#111827] rounded-lg p-8 space-y-4">
                      <h2 className="text-base font-semibold text-white">Ground-Truth Evaluation</h2>
                      <p className="text-sm text-slate-400 max-w-2xl">
                        The currently loaded report was analyzed from custom input without a paired ground-truth JSON file.
                        Load the synthetic sample dataset or generate a fresh synthetic benchmark run to inspect Precision, Recall, and F1 scores.
                      </p>
                      <button
                        onClick={loadSampleData}
                        className="px-4 py-2 text-xs font-medium bg-blue-600 hover:bg-blue-500 text-white rounded-md"
                      >
                        Load Synthetic Sample &amp; Ground Truth
                      </button>
                    </div>
                  ) : (
                    <>
                      <div className="border border-slate-800 bg-[#111827] rounded-lg px-5 py-4 text-xs text-slate-300 flex flex-wrap items-center justify-between gap-3">
                        <div>
                          <span className="font-semibold text-amber-300">Synthetic Evaluation Notice: </span>
                          <span>
                            {evaluation.notice ||
                              'Metrics below measure classifier detection against deterministically injected synthetic ground truth and do not establish real-world production accuracy.'}
                          </span>
                        </div>
                        <span className="font-mono tabular-nums text-slate-400">
                          GT: {evaluation.total_ground_truth} · Detected: {evaluation.total_detected}
                        </span>
                      </div>

                      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
                        <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                          <div className="text-xs text-slate-400">Micro Precision</div>
                          <div className="mt-2 text-3xl font-bold font-mono tabular-nums text-white">
                            {formatPct(evaluation.overall.precision)}
                          </div>
                          <div className="mt-1 text-xs font-mono tabular-nums text-slate-400">
                            TP {evaluation.overall.true_positives} / FP {evaluation.overall.false_positives}
                          </div>
                        </div>

                        <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                          <div className="text-xs text-slate-400">Micro Recall</div>
                          <div className="mt-2 text-3xl font-bold font-mono tabular-nums text-white">
                            {formatPct(evaluation.overall.recall)}
                          </div>
                          <div className="mt-1 text-xs font-mono tabular-nums text-slate-400">
                            TP {evaluation.overall.true_positives} / FN {evaluation.overall.false_negatives}
                          </div>
                        </div>

                        <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                          <div className="text-xs text-slate-400">Micro F1 Score</div>
                          <div className="mt-2 text-3xl font-bold font-mono tabular-nums text-emerald-400">
                            {formatPct(evaluation.overall.micro_f1)}
                          </div>
                          <div className="mt-1 text-xs text-slate-400">Weighted by failure count</div>
                        </div>

                        <div className="border border-slate-800 bg-[#111827] rounded-lg p-5">
                          <div className="text-xs text-slate-400">Macro F1 Score</div>
                          <div className="mt-2 text-3xl font-bold font-mono tabular-nums text-emerald-400">
                            {formatPct(evaluation.overall.macro_f1)}
                          </div>
                          <div className="mt-1 text-xs text-slate-400">Unweighted across 7 modes</div>
                        </div>
                      </div>

                      <div className="border border-slate-800 bg-[#111827] rounded-lg overflow-hidden">
                        <div className="px-5 py-4 border-b border-slate-800">
                          <h2 className="text-sm font-semibold text-white">Per-Failure-Mode Confusion &amp; F1 Breakdown</h2>
                        </div>
                        <div className="overflow-x-auto">
                          <table className="w-full text-left border-collapse text-sm">
                            <thead>
                              <tr className="border-b border-slate-800 text-xs text-slate-400">
                                <th className="py-3 px-5 font-medium">Failure Type</th>
                                <th className="py-3 px-4 font-medium text-right">Support</th>
                                <th className="py-3 px-4 font-medium text-right">TP</th>
                                <th className="py-3 px-4 font-medium text-right">FP</th>
                                <th className="py-3 px-4 font-medium text-right">FN</th>
                                <th className="py-3 px-4 font-medium text-right">Precision</th>
                                <th className="py-3 px-4 font-medium text-right">Recall</th>
                                <th className="py-3 px-5 font-medium text-right">F1 Score</th>
                              </tr>
                            </thead>
                            <tbody className="divide-y divide-slate-800/70 font-mono tabular-nums text-xs">
                              {evaluation.per_type.map((row) => (
                                <tr key={row.type} className="hover:bg-slate-800/30">
                                  <td className="py-3 px-5 text-slate-100">{row.type}</td>
                                  <td className="py-3 px-4 text-right text-slate-300">{row.support}</td>
                                  <td className="py-3 px-4 text-right text-emerald-400">{row.true_positives}</td>
                                  <td className="py-3 px-4 text-right text-amber-400">{row.false_positives}</td>
                                  <td className="py-3 px-4 text-right text-red-400">{row.false_negatives}</td>
                                  <td className="py-3 px-4 text-right text-slate-200">{formatPct(row.precision)}</td>
                                  <td className="py-3 px-4 text-right text-slate-200">{formatPct(row.recall)}</td>
                                  <td className="py-3 px-5 text-right font-semibold text-white">{formatPct(row.f1_score)}</td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      </div>
                    </>
                  )}
                </div>
              )}

              {/* ANALYZE & GENERATE SECTION */}
              {section === 'ingest' && (
                <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
                  <div className="lg:col-span-7 border border-slate-800 bg-[#111827] rounded-lg p-5 space-y-4">
                    <div>
                      <h2 className="text-sm font-semibold text-white">Analyze JSONL Execution Logs</h2>
                      <p className="text-xs text-slate-400 mt-1">
                        Paste JSON Lines records below or upload a .jsonl / .json report file. Executed directly by the Go analyzer binary.
                      </p>
                    </div>

                    <textarea
                      value={jsonlInput}
                      onChange={(e) => setJsonlInput(e.target.value)}
                      rows={12}
                      spellCheck={false}
                      aria-label="JSONL log input"
                      className="w-full bg-[#090D16] border border-slate-800 rounded-md p-3 font-mono text-xs text-slate-100 focus:outline-none focus:border-blue-500"
                    />

                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="timeout-ms-input">
                          Timeout Threshold (ms)
                        </label>
                        <input
                          id="timeout-ms-input"
                          type="number"
                          min={100}
                          max={300000}
                          value={timeoutMs}
                          onChange={(e) => setTimeoutMs(Number(e.target.value) || 5000)}
                          className="w-full bg-[#090D16] border border-slate-800 rounded-md px-3 py-2 font-mono text-xs text-slate-100 focus:outline-none focus:border-blue-500"
                        />
                      </div>
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="repeat-threshold-input">
                          Repeated Call Threshold
                        </label>
                        <input
                          id="repeat-threshold-input"
                          type="number"
                          min={2}
                          max={20}
                          value={repeatThreshold}
                          onChange={(e) => setRepeatThreshold(Number(e.target.value) || 3)}
                          className="w-full bg-[#090D16] border border-slate-800 rounded-md px-3 py-2 font-mono text-xs text-slate-100 focus:outline-none focus:border-blue-500"
                        />
                      </div>
                    </div>

                    <div className="flex items-center gap-3">
                      <button
                        onClick={handleAnalyzeCustom}
                        disabled={busy}
                        className="inline-flex items-center gap-2 px-4 py-2 text-xs font-medium bg-blue-600 hover:bg-blue-500 disabled:opacity-60 text-white rounded-md transition-colors"
                      >
                        <Play className="w-3.5 h-3.5" />
                        <span>{busy ? 'Analyzing...' : 'Run Go Analyzer'}</span>
                      </button>
                      <button
                        onClick={() => fileInputRef.current?.click()}
                        className="inline-flex items-center gap-2 px-4 py-2 text-xs font-medium border border-slate-700 hover:border-slate-600 text-slate-200 rounded-md transition-colors"
                      >
                        <Upload className="w-3.5 h-3.5" />
                        <span>Choose File</span>
                      </button>
                    </div>
                  </div>

                  <div className="lg:col-span-5 border border-slate-800 bg-[#111827] rounded-lg p-5 space-y-4">
                    <div>
                      <h2 className="text-sm font-semibold text-white">Synthetic Log Generator</h2>
                      <p className="text-xs text-slate-400 mt-1">
                        Generate reproducible synthetic runs with all seven failure modes and evaluate classifier accuracy against ground truth.
                      </p>
                    </div>

                    <div className="space-y-3">
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="gen-runs-input">
                          Synthetic Run Count (10–500)
                        </label>
                        <input
                          id="gen-runs-input"
                          type="number"
                          min={10}
                          max={500}
                          value={genRuns}
                          onChange={(e) => setGenRuns(Number(e.target.value) || 100)}
                          className="w-full bg-[#090D16] border border-slate-800 rounded-md px-3 py-2 font-mono text-xs text-slate-100 focus:outline-none focus:border-blue-500"
                        />
                      </div>
                      <div>
                        <label className="block text-xs text-slate-400 mb-1" htmlFor="gen-seed-input">
                          Deterministic Random Seed
                        </label>
                        <input
                          id="gen-seed-input"
                          type="number"
                          min={1}
                          max={999999}
                          value={genSeed}
                          onChange={(e) => setGenSeed(Number(e.target.value) || 42)}
                          className="w-full bg-[#090D16] border border-slate-800 rounded-md px-3 py-2 font-mono text-xs text-slate-100 focus:outline-none focus:border-blue-500"
                        />
                      </div>
                    </div>

                    <button
                      onClick={handleGenerateSynthetic}
                      disabled={busy}
                      className="w-full inline-flex items-center justify-center gap-2 px-4 py-2 text-xs font-medium bg-slate-800 hover:bg-slate-700 border border-slate-700 text-white rounded-md transition-colors"
                    >
                      <Activity className="w-3.5 h-3.5" />
                      <span>{busy ? 'Generating...' : 'Generate & Evaluate Dataset'}</span>
                    </button>

                    <div className="pt-3 border-t border-slate-800 text-xs text-slate-400 space-y-1.5">
                      <div className="font-medium text-slate-300">CLI Equivalents</div>
                      <pre className="bg-[#090D16] border border-slate-800 rounded p-2.5 overflow-x-auto text-[11px] text-slate-300">
{`agent-log-analyzer gen --runs ${genRuns} --seed ${genSeed} --output testdata/sample.jsonl
agent-log-analyzer analyze --input testdata/sample.jsonl --format table
agent-log-analyzer evaluate --input testdata/sample.jsonl --ground-truth testdata/ground_truth.json`}
                      </pre>
                    </div>
                  </div>
                </div>
              )}
            </>
          )}
        </main>
      </div>
    </div>
  );
}
