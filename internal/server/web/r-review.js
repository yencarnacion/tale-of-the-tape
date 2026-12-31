// Review controls share the same server-side cohort across every dashboard.
const rReviewLabels = {
  loss_beyond_1r: 'Loss below −1R',
  gave_back_1r: 'Gave back at least 1R',
  reached_2r_closed_below_1r: 'Reached +2R, closed below +1R'
};
let reviewFilters = { risk_coverage: '', management: '', review: '', r_bucket: '', tag_id: '', untagged: '' };
const rBucketLabels = {
  below_minus_1: 'Below −1R', minus_1_to_minus_quarter: '−1R to <−0.25R', near_flat: '−0.25R to <+0.25R',
  quarter_to_1: '+0.25R to <+1R', '1_to_2': '+1R to <+2R', '2_to_3': '+2R to <+3R', '3_plus': '+3R and above'
};
function rNumber(value) { return value == null || !Number.isFinite(value) ? '—' : `${value > 0 ? '+' : ''}${decimal(value)}R`; }
function rQuality(t) { return t.risk_metrics?.excursion_quality === 'approximate' ? '≈ ' : ''; }
function rValue(t, key) { return `${key !== 'net_r' ? rQuality(t) : ''}${rNumber(t.risk_metrics?.[key])}`; }
function rReviewQuery() {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(reviewFilters)) if (value) params.set(key, value);
  return params.toString();
}
function saveReviewFilters() { localStorage.setItem('tale-r-review', JSON.stringify(reviewFilters)); }
function resetReviewFilters() {
  reviewFilters = { risk_coverage: '', management: '', review: '', r_bucket: '', tag_id: '', untagged: '' };
  localStorage.removeItem('tale-r-review');
}
function reviewFilterText() {
  const f = reviewFilters;
  return [f.risk_coverage && `${f.risk_coverage === 'known' ? 'Known' : 'Missing'} risk`,
    f.management && (f.management === 'adds' ? 'With later adds' : 'Without later adds'),
    rReviewLabels[f.review], rBucketLabels[f.r_bucket], f.tag_id && tagFilterLabel(f.tag_id), f.with_tag && tagFilterLabel(f.with_tag), f.costs && 'Exclude pending costs', f.untagged && 'Untagged'].filter(Boolean).join(' · ');
}
function setRReviewFilter(key, value) {
  // A shortcut replaces the R review slice, retaining date/symbol/side filters.
  for (const k of ['risk_coverage', 'management', 'review', 'r_bucket']) reviewFilters[k] = '';
  reviewFilters[key] = String(value); saveReviewFilters(); tradePage = 0; navigate('trades');
}
function selectSetup(tagID) {
  reviewFilters.with_tag='';
  reviewFilters.tag_id = tagID ? String(tagID) : ''; reviewFilters.untagged = tagID ? '' : '1';
  for (const key of ['risk_coverage', 'management', 'review', 'r_bucket']) reviewFilters[key] = '';
  saveReviewFilters(); tradePage = 0; render();
}
function clearRReviewFilters() { resetReviewFilters(); tradePage = 0; render(); }
function rFilterControls() {
  const options = (selected, items) => items.map(([value, label]) => `<option value="${esc(value)}" ${value === selected ? 'selected' : ''}>${esc(label)}</option>`).join('');
  return `<label>Risk coverage <select id="risk-coverage">${options(reviewFilters.risk_coverage, [['', 'All trades'], ['known', 'Known risk'], ['missing', 'Missing risk']])}</select></label>
    <label>Position management <select id="risk-management">${options(reviewFilters.management, [['', 'All'], ['adds', 'With later adds'], ['no_adds', 'Without later adds']])}</select></label>
    <label>Review focus <select id="risk-focus">${options(reviewFilters.review, [['', 'All'], ...Object.entries(rReviewLabels)])}</select></label>
    <label>Net R outcome <select id="risk-bucket">${options(reviewFilters.r_bucket, [['', 'All'], ...Object.entries(rBucketLabels)])}</select></label>
    ${reviewFilterText() ? `<button onclick="clearRReviewFilters()">Clear R / tag filters</button>` : ''}`;
}
function applyRReviewControls() {
  for (const [key, id] of [['risk_coverage', '#risk-coverage'], ['management', '#risk-management'], ['review', '#risk-focus'], ['r_bucket', '#risk-bucket']]) {
    if ($(id)) reviewFilters[key] = $(id).value;
  }
  saveReviewFilters();
}
function riskCoverageText(known, total) { return `${known} / ${total} trades${known < total ? ' · partial coverage' : ''}`; }
function rReviewCards(summary, review) {
  return `<div class="cards r-cards">${[
    metric('Net R · known risk', rNumber(review.total_r), (review.total_r || 0) >= 0 ? 'green' : 'red'),
    metric('Expectancy per trade', rNumber(summary.average_r)),
    metric('R-based SQN', riskSQNDisplay(summary)),
    metric('Median trade', rNumber(review.median_r)),
    metric('Average winner', rNumber(review.average_winner_r), 'green'),
    metric('Average loser', rNumber(review.average_loser_r), 'red')
  ].join('')}</div>`;
}
function rReviewPanel(summary, review) {
  const shortcut = (title, count, key, value) => `<button class="review-shortcut" onclick="setRReviewFilter('${key}','${value}')"><strong>${count}</strong><span>${title}</span><small>Review trades →</small></button>`;
  const max = Math.max(1, ...review.distribution.map(b => b.count));
  return `<section class="panel r-review" id="r-review"><div class="toolbar"><h2>Review in R</h2><span class="coverage-badge">${riskCoverageText(review.known, review.total)}</span></div>
    <p class="muted">1R is the actual opening position’s risk to its original stop. Later adds do not reset 1R; net R includes the whole trade. Sum of R is a review measure, not an account return.</p>
    ${rReviewCards(summary, review)}
    ${review.missing ? `<p class="coverage-warning">${review.missing} trades have no usable initial risk (${money(review.missing_net)} net). R statistics describe only the ${review.known} covered trades (${money(review.known_net)} net). <button onclick="setRReviewFilter('risk_coverage','missing')">Inspect missing risk</button></p>` : ''}
    <h3>Choose trades to review</h3><div class="review-shortcuts">
    ${shortcut('Loss below −1R', review.loss_beyond_1r, 'review', 'loss_beyond_1r')}
    ${shortcut('Gave back at least 1R', review.gave_back_1r, 'review', 'gave_back_1r')}
    ${shortcut('Reached +2R, closed below +1R', review.reached_2r_closed_below_1r, 'review', 'reached_2r_closed_below_1r')}
    ${shortcut('Trades with later adds', review.later_adds, 'management', 'adds')}
    </div><p class="muted">These are review prompts, not rule violations. Giveback is MFE minus final net P&amp;L; a perfect exit at MFE was not necessarily possible. Opportunity prompts use only complete excursions (${review.excursion_trades}/${review.known} risk-covered trades; ${review.approximate_excursion_trades} approximate excluded).</p>
    <div class="chart-grid"><section><h3>Where the outcomes land</h3><p class="muted">Realized net R. The middle band describes small outcomes, not the app’s dollar scratch classification.</p><div class="r-distribution">${review.distribution.map(b => `<button onclick="setRReviewFilter('r_bucket','${b.key}')" class="r-bin"><span>${b.label}</span><span class="r-bin-track"><i style="width:${b.count / max * 100}%"></i></span><strong>${b.count}</strong><small>${rNumber(b.total_r)}</small></button>`).join('')}</div></section>
    <section><h3>Daily cumulative R</h3><div id="r-equity-chart" class="small-chart"></div><p class="muted">Closed trades, grouped by exit date. Only known-risk trades contribute; days without risk data are gaps. Read partial-coverage curves as a subset.</p></section></div>
    <details><summary>How to read this review</summary><p>Compare expectancy and the distribution, then inspect the underlying trades. MFE and MAE use the actual position path, including adds and partials. They cannot show whether breakeven was revisited after a particular trigger. That requires an ordered quote replay.</p><p>SQN needs at least 30 covered trades and nonzero R variation. Never treat an apparently strong score from sparse setup tags as a validated edge.</p></details>
    </section>`;
}
function drawRReview(review) {
  const el = $('#r-equity-chart'); if (!el) return;
  if (!review.known) { el.textContent = 'No recovered initial risk in this selection.'; return; }
  const chart = LightweightCharts.createChart(el, { autoSize: true, height: 240, layout: { background: { color: '#161b22' }, textColor: '#c9d1d9' }, grid: { vertLines: { color: '#21262d' }, horzLines: { color: '#21262d' } } });
  const line = chart.addSeries(LightweightCharts.LineSeries, { color: '#58a6ff', lineWidth: 2, title: 'Cumulative R', priceFormat: { type: 'custom', minMove: .01, formatter: rNumber } });
  line.setData(review.days.map(d => d.cumulative_r == null ? { time: d.date } : { time: d.date, value: d.cumulative_r }));
  chart.timeScale().fitContent();
}
function rSetupTable(items) {
  if (!items?.length) return '';
  return `<section class="panel" id="r-setups"><h2>Review by setup / tag</h2><p class="muted">These are your recorded tags, not inferred setups. Multiple tags overlap; rows do not add to the portfolio. Use a tag to focus the dashboard, then open Trades to inspect its entries.</p><div class="table-scroll"><table><thead><tr><th>Tag</th><th>Risk coverage</th><th>Net R</th><th>Avg R</th><th>R SQN</th><th>Avg MFE R</th><th>Losses &lt;−1R</th><th>With adds</th><th>Review</th></tr></thead><tbody>${items.map(item => {
    const r = item.r_review;
    return `<tr><td>${esc(item.name)}</td><td>${r.known}/${r.total}${r.known < r.total ? ' · partial' : ''}</td><td>${rNumber(r.total_r)}</td><td>${rNumber(item.summary.average_r)}</td><td>${riskSQNDisplay(item.summary)}</td><td>${rNumber(r.average_mfe_r)} <small>n=${r.excursion_trades}</small></td><td>${r.loss_beyond_1r}</td><td>${r.later_adds}</td><td><button onclick="selectSetup(${Number(item.tag_id || 0)})">Focus tag</button></td></tr>`;
  }).join('')}</tbody></table></div></section>`;
}
function tradeRCells(t) {
  const m = t.risk_metrics;
  return `<td class="${m?.net_r > 0 ? 'green' : m?.net_r < 0 ? 'red' : ''}">${rValue(t, 'net_r')}</td><td>${rValue(t, 'mfe_r')}</td><td>${rValue(t, 'mae_r')}</td><td>${rValue(t, 'giveback_r')}</td>`;
}
function tradeReviewLabel(t) {
  if (!t.risk_metrics) return '<span class="muted">Risk unavailable</span>';
  const labels = t.risk_metrics.flags.map(f => f === 'later_adds' ? 'Later adds' : rReviewLabels[f]);
  return labels.map(label => `<span class="review-label">${esc(label)}</span>`).join('') || '—';
}
function tradeROverview(t) {
  const m = t.risk_metrics;
  if (!m) return '';
  return `<div class="cards r-cards">${metric('Net result', rNumber(m.net_r), m.net_r >= 0 ? 'green' : 'red')}${metric('MFE', rValue(t, 'mfe_r'))}${metric('MAE', rValue(t, 'mae_r'))}${metric('Giveback from MFE', rValue(t, 'giveback_r'))}${metric('Net / positive MFE', m.capture == null ? '—' : percent(m.capture))}</div><p>${tradeReviewLabel(t)}</p><p class="muted">${m.excursion_quality === 'approximate' ? '≈ Approximate excursions; excluded from opportunity review prompts.' : m.excursion_quality === 'complete' ? 'Complete excursion result for the actual position path.' : 'Calculate MFE / MAE to add opportunity context.'} Giveback is hindsight, not an achievable exit target.${m.has_later_adds ? ' A loss beyond −1R may reflect added risk; inspect the fills and stop history before judging it.' : ''}</p>`;
}
function downloadRiskCSV(rows) {
  const headers = ['trade_id', 'symbol', 'direction', 'entry_time_utc', 'exit_time_utc', 'net_usd', 'initial_risk_usd', 'entry_limit_risk_usd', 'net_r', 'mfe_r', 'mae_r', 'giveback_r', 'capture_ratio', 'later_adds', 'risk_status', 'excursion_quality', 'review_flags', 'tags'];
  const safe = v => { let s = v == null ? '' : String(v); if (typeof v === 'string' && /^[=+\-@\t\r]/.test(s)) s = "'" + s; return `"${s.replaceAll('"', '""')}"`; };
  const values = rows.map(t => [t.id, t.symbol, t.direction, new Date(t.entry_at / 1000).toISOString(), new Date(t.exit_at / 1000).toISOString(), t.net / 1e6, t.risk_metrics ? t.initial_risk.dollars / 1e6 : null, t.initial_risk?.entry_limit_risk == null ? null : t.initial_risk.entry_limit_risk / 1e6, t.risk_metrics?.net_r, t.risk_metrics?.mfe_r, t.risk_metrics?.mae_r, t.risk_metrics?.giveback_r, t.risk_metrics?.capture, t.risk_metrics?.has_later_adds, t.initial_risk?.status || 'unavailable', t.risk_metrics?.excursion_quality, t.risk_metrics?.flags.join(' | '), (t.tags || []).map(x => x.name).join(' | ')]);
  const csv = [headers, ...values].map(row => row.map(safe).join(',')).join('\r\n');
  const link = document.createElement('a'), url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }));
  link.href = url; link.download = `trade-review-${dateStart || 'all'}-${dateEnd || 'dates'}.csv`; link.click(); setTimeout(() => URL.revokeObjectURL(url), 1000);
}
async function exportRiskCSV() {
  try { downloadRiskCSV(await api('/api/v1/trades' + query())); } catch (error) { alert(error.message); }
}
function restoreReviewFilters() {
  try {
    const saved = JSON.parse(localStorage.getItem('tale-r-review') || '{}');
    if (saved.costs==='statement') reviewFilters.costs='statement';
    if (/^[1-9]\d*$/.test(saved.with_tag||'')) reviewFilters.with_tag=String(saved.with_tag);
    const allowed = { risk_coverage: ['', 'known', 'missing'], management: ['', 'adds', 'no_adds'], review: ['', ...Object.keys(rReviewLabels)], r_bucket: ['', ...Object.keys(rBucketLabels)], untagged: ['', '1'] };
    for (const [key, values] of Object.entries(allowed)) if (values.includes(saved[key])) reviewFilters[key] = saved[key];
    if (/^[1-9]\d*$/.test(saved.tag_id || '')) reviewFilters.tag_id = saved.tag_id;
  } catch (_) { /* Ignore invalid stored preferences. */ }
}
