let state = {
  report: null,
  evaluation: null,
  selectedRunId: null,
};

function switchView(viewId) {
  document.querySelectorAll('.nav-item').forEach((btn) => {
    btn.classList.toggle('active', btn.dataset.view === viewId);
  });
  document.querySelectorAll('.view').forEach((sec) => {
    sec.classList.toggle('active', sec.id === `view-${viewId}`);
  });
  const activeBtn = document.querySelector(`.nav-item[data-view="${viewId}"]`);
  document.getElementById('breadcrumb-page').textContent = activeBtn ? activeBtn.textContent : viewId;
}

document.querySelectorAll('.nav-item').forEach((btn) => {
  btn.addEventListener('click', () => switchView(btn.dataset.view));
});

async function loadSampleData() {
  const res = await fetch('/api/sample-data');
  if (!res.ok) return;
  const data = await res.json();
  state.report = data.report;
  state.evaluation = data.evaluation;
  state.selectedRunId = data.report?.run_timelines?.[0]?.run_id || null;
  renderAll();
}

function renderAll() {
  renderOverview();
  renderTimelines();
  renderEvaluation();
}

function renderOverview() {
  const rep = state.report;
  if (!rep) return;

  const kpis = [
    { label: 'Total Runs', value: rep.total_runs },
    { label: 'Total Steps', value: rep.total_steps },
    { label: 'Detected Failures', value: rep.total_failures },
    { label: 'Failing Runs', value: rep.failing_runs },
  ];

  const kpiGrid = document.getElementById('kpi-grid');
  kpiGrid.innerHTML = '';
  kpis.forEach((k) => {
    const card = document.createElement('div');
    card.className = 'kpi-card';
    card.innerHTML = `<div class="kpi-label">${k.label}</div><div class="kpi-value">${k.value}</div>`;
    kpiGrid.appendChild(card);
  });

  renderBars('chart-types', rep.type_summaries || []);
  renderBars('chart-tools', rep.tool_summaries || []);

  const tbody = document.getElementById('top-runs-body');
  tbody.innerHTML = '';
  (rep.top_failing_runs || []).forEach((run) => {
    const tr = document.createElement('tr');
    tr.innerHTML = `
      <td style="font-family: ui-monospace, monospace">${escapeHtml(run.run_id)}</td>
      <td class="num">${run.total_steps}</td>
      <td class="num">${run.total_latency_ms}</td>
      <td class="num">${run.failure_count}</td>
      <td>${escapeHtml((run.failure_types || []).join(', '))}</td>
    `;
    tr.addEventListener('click', () => {
      state.selectedRunId = run.run_id;
      switchView('timelines');
      renderTimelines();
    });
    tbody.appendChild(tr);
  });
}

function renderBars(containerId, items) {
  const el = document.getElementById(containerId);
  el.innerHTML = '';
  const max = Math.max(1, ...items.map((i) => i.count));
  items.forEach((item) => {
    const pct = Math.round((item.count / max) * 100);
    const row = document.createElement('div');
    row.className = 'bar-row';
    row.innerHTML = `
      <div class="bar-meta"><span>${escapeHtml(item.name)}</span><span>${item.count}</span></div>
      <div class="bar-track"><div class="bar-fill" style="width:${pct}%"></div></div>
    `;
    el.appendChild(row);
  });
}

function renderTimelines() {
  const rep = state.report;
  if (!rep) return;
  const q = (document.getElementById('run-search').value || '').toLowerCase();
  const list = document.getElementById('run-list');
  list.innerHTML = '';

  const runs = (rep.run_timelines || []).filter((r) => {
    if (!q) return true;
    return r.run_id.toLowerCase().includes(q) ||
      r.steps.some((s) => (s.failures || []).some((f) => f.type.toLowerCase().includes(q)));
  });

  runs.forEach((r) => {
    const div = document.createElement('div');
    div.className = `run-item ${r.run_id === state.selectedRunId ? 'active' : ''}`;
    div.innerHTML = `<span>${escapeHtml(r.run_id)}</span><span>${r.failure_count} fail · ${r.total_steps} steps</span>`;
    div.addEventListener('click', () => {
      state.selectedRunId = r.run_id;
      renderTimelines();
    });
    list.appendChild(div);
  });

  const active = runs.find((r) => r.run_id === state.selectedRunId) || runs[0];
  const container = document.getElementById('timeline-steps');
  const title = document.getElementById('timeline-title');
  container.innerHTML = '';
  if (!active) {
    title.textContent = 'Execution Timeline';
    return;
  }

  title.textContent = `Execution Timeline · ${active.run_id}`;
  active.steps.forEach((st) => {
    const card = document.createElement('div');
    card.className = 'step-card';
    const failuresHtml = (st.failures || [])
      .map((f) => `<div class="step-failure"><strong>${escapeHtml(f.type)}</strong>: ${escapeHtml(f.explanation)}</div>`)
      .join('');
    card.innerHTML = `
      <div class="step-head">
        <span>Step ${st.step} · ${escapeHtml(st.tool || 'final')}</span>
        <span>${escapeHtml(st.status)} · ${st.latency_ms} ms</span>
      </div>
      <div class="step-io">Input: ${escapeHtml(st.input_preview || '-')}</div>
      <div class="step-io">Output: ${escapeHtml(st.output_preview || '-')}</div>
      ${failuresHtml}
    `;
    container.appendChild(card);
  });
}

function renderEvaluation() {
  const ev = state.evaluation;
  const tbody = document.getElementById('eval-body');
  const notice = document.getElementById('eval-notice');
  tbody.innerHTML = '';
  if (!ev) {
    notice.textContent = 'No ground-truth evaluation dataset loaded.';
    return;
  }
  notice.textContent = ev.notice || '';
  (ev.per_type || []).forEach((row) => {
    const tr = document.createElement('tr');
    tr.innerHTML = `
      <td style="font-family: ui-monospace, monospace">${escapeHtml(row.type)}</td>
      <td class="num">${row.support}</td>
      <td class="num">${row.true_positives}</td>
      <td class="num">${row.false_positives}</td>
      <td class="num">${row.false_negatives}</td>
      <td class="num">${(row.precision * 100).toFixed(1)}%</td>
      <td class="num">${(row.recall * 100).toFixed(1)}%</td>
      <td class="num">${(row.f1_score * 100).toFixed(1)}%</td>
    `;
    tbody.appendChild(tr);
  });
}

function escapeHtml(str) {
  return String(str || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

document.getElementById('run-search').addEventListener('input', renderTimelines);
document.getElementById('btn-load-sample').addEventListener('click', loadSampleData);
document.getElementById('file-upload').addEventListener('change', async (e) => {
  const file = e.target.files[0];
  if (!file) return;
  const text = await file.text();
  if (file.name.endsWith('.json')) {
    const parsed = JSON.parse(text);
    state.report = parsed.report || parsed;
    state.selectedRunId = state.report?.run_timelines?.[0]?.run_id || null;
    switchView('overview');
    renderAll();
  } else {
    document.getElementById('jsonl-input').value = text;
  }
});

document.getElementById('btn-analyze-text').addEventListener('click', async () => {
  const jsonl = document.getElementById('jsonl-input').value;
  const res = await fetch('/api/analyze', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ jsonl }),
  });
  if (!res.ok) return;
  const data = await res.json();
  state.report = data.report;
  state.selectedRunId = state.report?.run_timelines?.[0]?.run_id || null;
  switchView('overview');
  renderAll();
});

loadSampleData();
