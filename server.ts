import express from 'express';
import { execFile } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';
import { createServer as createViteServer } from 'vite';

const execFileAsync = promisify(execFile);

const ROOT_DIR = process.cwd();
const BIN_PATH = path.resolve(ROOT_DIR, 'bin', 'agent-log-analyzer');
const SAMPLE_JSONL = path.resolve(ROOT_DIR, 'testdata', 'sample.jsonl');
const SAMPLE_GT = path.resolve(ROOT_DIR, 'testdata', 'ground_truth.json');

function resolveAnalyzerCommand(): { cmd: string; prefixArgs: string[] } {
  if (fs.existsSync(BIN_PATH)) {
    return { cmd: BIN_PATH, prefixArgs: [] };
  }
  const goBin = process.env.GO_BIN || 'go';
  return { cmd: goBin, prefixArgs: ['run', './cmd/agent-log-analyzer'] };
}

function sanitizeReportPaths<T extends { input_files?: string[] }>(rep: T, displayNames: string[]): T {
  return { ...rep, input_files: displayNames };
}

async function runAnalyzer(args: string[]): Promise<string> {
  const { cmd, prefixArgs } = resolveAnalyzerCommand();
  const { stdout } = await execFileAsync(cmd, [...prefixArgs, ...args], {
    cwd: ROOT_DIR,
    maxBuffer: 32 * 1024 * 1024,
    timeout: 20000,
  });
  return stdout;
}

function clampInt(val: unknown, fallback: number, min: number, max: number): number {
  const n = typeof val === 'number' ? Math.trunc(val) : Number.parseInt(String(val ?? ''), 10);
  if (!Number.isFinite(n)) return fallback;
  return Math.max(min, Math.min(max, n));
}

async function startServer() {
  const app = express();
  app.use(express.json({ limit: '15mb' }));

  app.get('/api/health', (_req, res) => {
    res.json({ ok: true, binaryAvailable: fs.existsSync(BIN_PATH) });
  });

  app.get('/api/sample-data', async (_req, res) => {
    try {
      if (!fs.existsSync(SAMPLE_JSONL)) {
        await runAnalyzer(['gen', '--runs', '100', '--seed', '42', '--output', 'testdata/sample.jsonl', '--ground-truth', 'testdata/ground_truth.json']);
      }
      const [reportRaw, evalRaw] = await Promise.all([
        runAnalyzer(['analyze', '--input', 'testdata/sample.jsonl', '--format', 'json']),
        runAnalyzer(['evaluate', '--input', 'testdata/sample.jsonl', '--ground-truth', 'testdata/ground_truth.json', '--format', 'json']),
      ]);
      res.json({
        report: sanitizeReportPaths(JSON.parse(reportRaw), ['testdata/sample.jsonl']),
        evaluation: JSON.parse(evalRaw),
      });
    } catch (err) {
      console.error('Failed to load sample data via Go analyzer:', err);
      res.status(500).json({ error: 'Unable to execute analyzer on sample dataset.' });
    }
  });

  app.post('/api/analyze', async (req, res) => {
    const body = req.body as { jsonl?: unknown; timeoutMs?: unknown; repeatThreshold?: unknown; format?: unknown };
    if (typeof body?.jsonl !== 'string' || body.jsonl.trim().length === 0) {
      res.status(400).json({ error: 'Request must include non-empty jsonl text.' });
      return;
    }
    if (body.jsonl.length > 10 * 1024 * 1024) {
      res.status(413).json({ error: 'JSONL payload exceeds 10 MiB limit.' });
      return;
    }

    const timeoutMs = clampInt(body.timeoutMs, 5000, 100, 300000);
    const repeatThreshold = clampInt(body.repeatThreshold, 3, 2, 20);
    const reqFormat = body.format === 'markdown' ? 'markdown' : 'json';

    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'ala-analyze-'));
    try {
      const inputFile = path.resolve(tmpDir, 'input.jsonl');
      if (!inputFile.startsWith(tmpDir + path.sep)) {
        res.status(400).json({ error: 'Invalid temporary file path.' });
        return;
      }
      fs.writeFileSync(inputFile, body.jsonl, 'utf8');

      const [jsonOut, mdOut] = await Promise.all([
        runAnalyzer([
          'analyze',
          '--input', inputFile,
          '--format', 'json',
          '--timeout-ms', String(timeoutMs),
          '--repeat-threshold', String(repeatThreshold),
        ]),
        reqFormat === 'markdown'
          ? runAnalyzer([
              'analyze',
              '--input', inputFile,
              '--format', 'markdown',
              '--timeout-ms', String(timeoutMs),
              '--repeat-threshold', String(repeatThreshold),
            ])
          : Promise.resolve(''),
      ]);

      res.json({
        report: sanitizeReportPaths(JSON.parse(jsonOut), ['uploaded.jsonl']),
        markdown: mdOut || undefined,
      });
    } catch (err) {
      console.error('Analyze endpoint error:', err);
      res.status(500).json({ error: 'Failed to analyze JSONL payload.' });
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  app.post('/api/generate', async (req, res) => {
    const body = req.body as { runs?: unknown; seed?: unknown; timeoutMs?: unknown };
    const runs = clampInt(body?.runs, 100, 10, 500);
    const seed = clampInt(body?.seed, 42, 1, 999999);
    const timeoutMs = clampInt(body?.timeoutMs, 5000, 100, 300000);

    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'ala-gen-'));
    try {
      const jsonlFile = path.resolve(tmpDir, 'synthetic.jsonl');
      const gtFile = path.resolve(tmpDir, 'ground_truth.json');
      if (!jsonlFile.startsWith(tmpDir + path.sep) || !gtFile.startsWith(tmpDir + path.sep)) {
        res.status(400).json({ error: 'Invalid temporary file path.' });
        return;
      }

      await runAnalyzer([
        'gen',
        '--runs', String(runs),
        '--seed', String(seed),
        '--timeout-ms', String(timeoutMs),
        '--output', jsonlFile,
        '--ground-truth', gtFile,
      ]);

      const [reportRaw, evalRaw] = await Promise.all([
        runAnalyzer(['analyze', '--input', jsonlFile, '--format', 'json', '--timeout-ms', String(timeoutMs)]),
        runAnalyzer(['evaluate', '--input', jsonlFile, '--ground-truth', gtFile, '--format', 'json', '--timeout-ms', String(timeoutMs)]),
      ]);

      const previewLines = fs.readFileSync(jsonlFile, 'utf8').split('\n').slice(0, 12).join('\n');

      res.json({
        report: sanitizeReportPaths(JSON.parse(reportRaw), [`synthetic-seed-${seed}.jsonl`]),
        evaluation: JSON.parse(evalRaw),
        samplePreview: previewLines,
      });
    } catch (err) {
      console.error('Generate endpoint error:', err);
      res.status(500).json({ error: 'Failed to generate synthetic dataset.' });
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  app.post('/api/export-markdown', async (req, res) => {
    const body = req.body as { jsonl?: unknown; useSample?: unknown; timeoutMs?: unknown };
    const timeoutMs = clampInt(body?.timeoutMs, 5000, 100, 300000);

    if (body?.useSample) {
      try {
        const md = await runAnalyzer(['analyze', '--input', SAMPLE_JSONL, '--format', 'markdown', '--timeout-ms', String(timeoutMs)]);
        res.json({ markdown: md });
        return;
      } catch (err) {
        console.error('Markdown export error:', err);
        res.status(500).json({ error: 'Unable to export Markdown report.' });
        return;
      }
    }

    if (typeof body?.jsonl !== 'string' || body.jsonl.trim().length === 0) {
      res.status(400).json({ error: 'Missing jsonl payload.' });
      return;
    }

    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'ala-md-'));
    try {
      const inputFile = path.resolve(tmpDir, 'input.jsonl');
      fs.writeFileSync(inputFile, body.jsonl, 'utf8');
      const md = await runAnalyzer(['analyze', '--input', inputFile, '--format', 'markdown', '--timeout-ms', String(timeoutMs)]);
      res.json({ markdown: md });
    } catch (err) {
      console.error('Markdown export error:', err);
      res.status(500).json({ error: 'Unable to export Markdown report.' });
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  if (process.env.NODE_ENV !== 'production') {
    const vite = await createViteServer({
      server: { middlewareMode: true },
      appType: 'spa',
    });
    app.use(vite.middlewares);
  } else {
    const distDir = path.resolve(ROOT_DIR, 'dist');
    app.use(express.static(distDir));
    app.get('*', (_req, res) => {
      res.sendFile(path.join(distDir, 'index.html'));
    });
  }

  const PORT = 3000;
  app.listen(PORT, '0.0.0.0', () => {
    console.log(`agent-log-analyzer preview server listening on http://localhost:${PORT}`);
  });
}

startServer();
