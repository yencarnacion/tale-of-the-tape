// Shares dashboard date and cohort filters. Each group is a distinct set
// of round trips. Overlapping setup totals must never be added together.
let statsSearch = "",
  statsOrder = "count",
  statsDesc = true;
const dollars = (value) => (value == null ? "—" : money(value * 1e6));
const pfLabel = (x) =>
  x.profit_factor == null
    ? x.wins
      ? "No losses"
      : "—"
    : x.profit_factor.toFixed(2);
const moneyClass = (x) => (x > 0 ? "green" : x < 0 ? "red" : "muted");
let tagResults,
  tagNames = new Map();
function tagFilterLabel(id) {
  return tagNames.get(Number(id)) || "Tag #" + id;
}
function setTagFocus(id, second = "") {
  reviewFilters.tag_id = id > 0 ? String(id) : "";
  reviewFilters.untagged = id === 0 ? "1" : "";
  reviewFilters.with_tag = second ? String(second) : "";
  saveReviewFilters();
  tradePage = 0;
  statsSearch = "";
  render();
}
function statsCost(toggle) {
  reviewFilters.costs = toggle ? "statement" : "";
  saveReviewFilters();
  tradePage = 0;
  render();
}
function drillTag(id) {
  if (id !== null) {
    if (
      reviewFilters.tag_id &&
      id &&
      String(id) !== reviewFilters.tag_id &&
      !reviewFilters.with_tag
    )
      reviewFilters.with_tag = String(id);
    else if (!reviewFilters.tag_id) {
      reviewFilters.tag_id = id ? String(id) : "";
      reviewFilters.untagged = id ? "" : "1";
    }
  }
  saveReviewFilters();
  tradePage = 0;
  navigate("trades");
}
function sortStats(key) {
  statsDesc = key === statsOrder ? !statsDesc : key !== "name";
  statsOrder = key;
  paintStats();
}
const statsColumns = [
  ["name", "Tag"],
  ["count", "Trades"],
  ["days", "Days"],
  ["win_rate", "Win rate"],
  ["ev", "EV / trade"],
  ["profit_factor", "Profit factor"],
  ["net", "P&L"],
  ["average_r", "Avg R"],
  ["avg_win", "Avg win"],
  ["avg_loss", "Avg loss"],
  ["other_ev", "EV without"],
  ["pending_costs", "Unverified"],
];
function statsTable() {
  const visible = tagResults.rows.filter((x) =>
    x.name.toLowerCase().includes(statsSearch.trim().toLowerCase()),
  );
  const value = (x) =>
    statsOrder === "profit_factor" && x.losses === 0 && x.wins
      ? Infinity
      : x[statsOrder];
  visible.sort((a, b) => {
    const u = value(a),
      v = value(b);
    if (u == null || v == null) return (u == null) - (v == null);
    return (
      (statsDesc ? -1 : 1) *
      (typeof u === "string" ? u.localeCompare(v) : u - v)
    );
  });
  const headers = statsColumns
    .map(
      ([k, label]) =>
        `<th aria-sort="${statsOrder !== k ? "none" : statsDesc ? "descending" : "ascending"}"><button onclick="sortStats('${k}')">${label}${statsOrder === k ? (statsDesc ? " ↓" : " ↑") : ""}</button></th>`,
    )
    .join("");
  const body = visible
    .map((x) => {
      const color = /^#[\da-f]{6}$/i.test(x.color) ? x.color : "#8b949e";
      const drill =
        reviewFilters.with_tag &&
        String(x.id) !== reviewFilters.tag_id &&
        String(x.id) !== reviewFilters.with_tag
          ? `<span class="tag-name" style="border-left:4px solid ${color}" title="Clear one of the two tag filters to explore another combination">${esc(x.name)}</span>`
          : `<button class="tag-name" style="border-left:4px solid ${color}" onclick="drillTag(${x.id})" title="Review matching trades">${esc(x.name)} ↗</button>`;
      const action =
        reviewFilters.tag_id || reviewFilters.untagged || !x.id
          ? ""
          : `<button title="Compare other tags on trades carrying this tag" onclick="setTagFocus(${x.id})">Focus</button>`;
      return `<tr><td><div class="stat-tag">${drill}${action}</div></td>
   <td><b>${x.count}</b><small>${x.wins}W · ${x.losses}L · ${x.scratches}S</small></td>
   <td>${x.days}</td>
   <td>${percent(x.win_rate)}<small title="95% Wilson interval for win rate">${Math.round(x.low * 100)}–${Math.round(x.high * 100)}%</small></td>
   <td class="${moneyClass(x.ev)}"><strong>${dollars(x.ev)}</strong><small title="Excluding scratches">${x.wins + x.losses ? dollars(x.decisive_ev) + " decisive" : "—"}</small></td>
   <td>${pfLabel(x)}</td><td class="${moneyClass(x.net)}">${dollars(x.net)}</td>
   <td>${rNumber(x.average_r)}<small>${x.known_risk}/${x.count} risk</small></td>
   <td>${x.wins ? dollars(x.avg_win) : "—"}</td><td>${x.losses ? dollars(x.avg_loss) : "—"}</td><td>${dollars(x.other_ev)}</td><td>${x.pending_costs}</td></tr>`;
    })
    .join("");
  return body
    ? `<table class="tag-matrix"><thead><tr>${headers}</tr></thead><tbody>${body}</tbody></table>`
    : '<p class="muted">No matching tags. Try a wider date range or clear filters.</p>';
}
function paintStats() {
  $("#stats-table").innerHTML = statsTable();
}
function statsNotice(n) {
  return n
    ? `<p class="cost-note">Costs pending on ${n} YTT trade${n === 1 ? "" : "s"}. Dollar and R results use recorded charges until reconciled with Thinkorswim.</p>`
    : "";
}
function monthlyStats(rows, focused) {
  if (!rows.length) return "";
  const total = rows.length === 1 ? "1 month" : rows.length + " months";
  return `<details class="stat-months" ${focused && rows.length > 1 ? "open" : ""}>
    <summary>Monthly results · ${total} in this selection</summary>
    <div class="table-scroll"><table class="tag-matrix"><thead><tr>
    <th>Month</th><th>Trades</th><th>Days</th><th>Win rate</th><th>EV / trade</th><th>Profit factor</th><th>P&amp;L</th><th>Avg R</th><th>Unverified</th>
    </tr></thead><tbody>${rows
      .map(
        (m) => `<tr><td>${esc(m.name)}</td>
    <td>${m.count} <small>${m.wins}W · ${m.losses}L · ${m.scratches}S</small></td><td>${m.days}</td>
    <td>${percent(m.win_rate)}</td><td class="${moneyClass(m.ev)}">${dollars(m.ev)}</td><td>${pfLabel(m)}</td>
    <td class="${moneyClass(m.net)}">${dollars(m.net)}</td><td>${rNumber(m.average_r)}</td><td>${m.pending_costs}</td></tr>`,
      )
      .join("")}</tbody></table></div>
    <small>Only trades inside the selected dates are included. The first and last months may be partial.</small></details>`;
}
async function tagStats() {
  const [data, tags] = await Promise.all([
    api("/api/v1/analytics/tags" + query()),
    api("/api/v1/tags"),
  ]);
  tagResults = data;
  tagNames = new Map((tags || []).map((t) => [t.id, t.name]));
  const a = data.all,
    focused = reviewFilters.tag_id || reviewFilters.untagged;
  const options = (selected, skip) =>
    (tags || [])
      .filter((t) => String(t.id) !== skip)
      .map(
        (t) =>
          `<option value="${t.id}" ${String(t.id) === selected ? "selected" : ""}>${esc(t.name)}</option>`,
      )
      .join("");
  return `<div class="toolbar"><h2>Tag performance</h2><button onclick="drillTag(null)">Review ${a.count} trade${a.count === 1 ? "" : "s"} ↗</button></div>
 ${filters()}
 <section class="panel"><div class="toolbar">
 <label>Include trades with <select id="tag-focus" onchange="setTagFocus(Number(this.value))"><option value="-1">Any tag or none</option><option value="0" ${reviewFilters.untagged ? "selected" : ""}>Untagged only</option>${options(reviewFilters.tag_id)}</select></label>
 ${reviewFilters.tag_id ? `<label>And <select id="tag-companion" onchange="setTagFocus(Number(reviewFilters.tag_id), this.value)"><option value="">Any other tag or none</option>${options(reviewFilters.with_tag, reviewFilters.tag_id)}</select></label>` : ""}
 ${focused ? '<button onclick="setTagFocus(-1)">Clear tag focus</button>' : ""}
 <label><input type="checkbox" onchange="statsCost(this.checked)" ${reviewFilters.costs ? "checked" : ""}> Exclude unreconciled YTT trades</label>
 </div>
 ${statsNotice(a.pending_costs)}
 ${cohortOutcome || reviewFilters.r_bucket || reviewFilters.review ? '<p class="cost-note">An outcome filter is active. Clear it to measure the full win rate.</p>' : ""}
 <div class="cards">
 ${metric("Closed trades", a.count)}${metric("Win rate", percent(a.win_rate))}${metric("EV / trade", a.count ? dollars(a.ev) : "—", moneyClass(a.ev))}${metric("Profit factor", pfLabel(a))}${metric("P&L", dollars(a.net), moneyClass(a.net))}${metric("Avg R · " + a.known_risk + " known", rNumber(a.average_r))}
 </div>
 ${monthlyStats(data.monthly, focused)}
 <div class="toolbar"><input type="search" aria-label="Find a tag" id="stats-search" placeholder="Find a tag…" value="${esc(statsSearch)}" oninput="statsSearch=this.value;paintStats()"><span class="muted">Search filters rows. Focus narrows the whole sample. Click a tag for its trades.</span></div>
 <div class="table-scroll" id="stats-table">${statsTable()}</div>
 <p class="muted">Each closed trade counts once per tag. Rows overlap. ${focused ? "Rows show tags on the selected trades." : "The total includes untagged trades."}</p>
 <details><summary>How to read these numbers</summary>
 <p>W / L / S = wins, losses and scratches (within ±$${data.tolerance}). Win rate = wins divided by all trades. The smaller range is a 95% Wilson interval assuming independent outcomes. Trades on the same day may be related.</p>
 <p>EV is historical P&amp;L divided by all trades including scratches. Decisive EV excludes scratches. EV without compares trades in the same selection without that tag. Profit factor divides winning dollars by absolute losing dollars, excluding scratches. With no losses the ratio is undefined.</p>
 <p>Average R uses only verified initial-risk records. Unverified counts YTT trades awaiting statement reconciliation. A small sample or a few strong days can make a setup look better than it is.</p></details></section>`;
}

function journalPanel(t) {
  if (!t.ytt) return "";
  const { review: r, entry: c, statement, mode } = t.ytt;
  const fmt = (us) =>
    new Date(us / 1000).toLocaleTimeString("en-US", {
      timeZone: "America/New_York",
      hour12: false,
    });
  const line = [];
  if (c.action) line.push(c.action);
  if (c.setup)
    line.push(
      c.setup +
        " · rank " +
        (c.rank || "—") +
        " · quality " +
        (c.quality || "—") +
        (c.provisional ? " (provisional)" : ""),
    );
  if (c.bid > 0 && c.ask >= c.bid)
    line.push("Intent spread $" + ((c.ask - c.bid) / 1e6).toFixed(4));
  if (c.gap) {
    const g = c.gap;
    if (g.cavg) line.push("C/Avg " + g.cavg.toFixed(4));
    if (g.rth_vwap)
      line.push(
        "vs VWAP " + ((g.price / g.rth_vwap - 1) * 100).toFixed(2) + "%",
      );
    if (g.adr20) line.push("ADR20 " + (100 * g.adr20).toFixed(2) + "%");
    if (g.adr_moves)
      line.push(
        "From high / low " +
          g.adr_moves.from_high.toFixed(2) +
          " / " +
          g.adr_moves.from_low.toFixed(2) +
          " ADR",
      );
  }
  if (c.qqq?.cavg) line.push("QQQ C/Avg " + c.qqq.cavg.toFixed(4));
  if (c.entry_limit) line.push("Limit " + money(c.entry_limit));
  if (c.planned_stop) line.push("Original plan " + money(c.planned_stop));
  if (c.planned_qty && c.planned_stop && c.entry_limit)
    line.push(
      "Planned risk " +
        money(Math.abs(c.entry_limit - c.planned_stop) * c.planned_qty),
    );
  return `<section class="panel"><h3>YTT · ${esc(mode || "legacy")} · ${r.reviewed ? "Reviewed" : "Pending review"}</h3>
 ${statsNotice(statement ? 0 : 1)}<p>${esc(line.join(" · "))}</p>
 ${r.note ? `<p class="ytt-note">${esc(r.note)}</p>` : ""}
 ${c.stops?.length ? `<details><summary>Recorded stop observations · ET</summary><table><tr><th>Time</th><th>State</th><th>Shares</th><th>Stop</th></tr>${c.stops.map((o) => `<tr><td>${fmt(o.at_us)}</td><td>${esc(o.state)}</td><td>${o.quantity}</td><td>${money(o.price)}</td></tr>`).join("")}</table></details>` : ""}
 </section>`;
}

async function importing() {
  const batches = (await api("/api/v1/imports")) || [];
  return `<h2>Import a trading session</h2>
 <div class="drop"><input id="file" type="file" accept=".csv,.zip" onchange="clearPreview()">
 <p>Choose a YTT journal ZIP or a Thinkorswim CSV or ZIP. Preview checks overlaps before you commit.</p>
 <button onclick="previewImport()">Preview</button></div>
 <div id="preview" role="status"></div>
 <section class="panel"><h3>Previous imports</h3><table>${batches.map((b) => `<tr><td>${esc(b.filename)}</td><td>${b.accepted_rows} accepted</td><td>${b.rejected_rows} rejected</td></tr>`).join("")}</table></section>`;
}
let previewFile = null,
  token = "";
function clearPreview() {
  previewFile = null;
  token = "";
  $("#preview").replaceChildren();
}
async function previewImport() {
  const el = $("#preview"),
    file = $("#file").files[0];
  clearPreview();
  if (!file) {
    el.textContent = "Select a file first.";
    return;
  }
  const form = new FormData();
  form.append("file", file);
  el.textContent = "Checking…";
  try {
    const p = await api("/api/v1/imports/preview", {
      method: "POST",
      body: form,
    });
    if (!el.isConnected || file !== $("#file").files[0]) return;
    previewFile = file;
    token = p.token;
    const c = p.check,
      warnings = [
        ...(p.warnings || []),
        ...(p.rejected_rows || []).map((row) => row.reason),
      ];
    el.innerHTML = `<section class="panel"><h3>${esc(c.source)}${c.date ? " · " + esc(c.date) : ""} · ${p.accepted_rows} execution${p.accepted_rows === 1 ? "" : "s"}</h3>
  <p>${(p.symbols || []).map(esc).join(", ")} · ${p.skipped_rows} skipped · ${(p.rejected_rows || []).length} rejected</p>
  ${
    c.source === "YTT"
      ? `${c.mode && c.mode !== "live" ? `<p class="cost-note">This ${esc(c.mode)} journal will count in performance statistics. Keep practice sessions in a separate database.</p>` : ""}
  <p>${c.closed} closed · ${c.open} open · ${money(c.gross)} gross on closed trades · ${c.tagged} tagged · ${c.notes} trade note${c.notes === 1 ? "" : "s"} · ${c.planned} with a planned stop</p>
  <p>Open trades stay outside statistics. Re-export after closing. Plans alone do not establish risk. Costs remain provisional until a matching statement arrives.</p>
  <p>New tags are added. Existing assignments and local notes stay in place. YTT notes are shown separately.</p>`
      : ""
  }
  ${warnings.length ? `<details><summary>Warnings and rejected rows</summary><ul>${warnings.map((item) => `<li>${esc(item)}</li>`).join("")}</ul></details>` : ""}
  ${
    c.duplicate
      ? "<p>Already imported. No changes needed.</p>"
      : `<p>${c.matched} executions already matched.</p>
  ${
    c.reconciled
      ? `<p>Use statement costs for ${c.reconciled} matching fills. Recalculate excursions if costs change.</p>
  <label><input type="checkbox" required id="same-account"> I verified the statement and YTT trades belong to the same account.</label>`
      : ""
  }
  <button id="commit-import" onclick="commitImport()">Commit import</button>`
  }</section>`;
  } catch (e) {
    el.textContent = e.message;
  }
}
async function commitImport() {
  const b = $("#commit-import"),
    el = $("#preview"),
    same = $("#same-account");
  if (!b || b.disabled || !previewFile || previewFile !== $("#file").files[0])
    return;
  if (same && !same.checked) {
    same.focus();
    same.reportValidity();
    return;
  }
  b.disabled = true;
  $("#file").disabled = true;
  try {
    const result = await api("/api/v1/imports/commit", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        token,
        filename: previewFile.name,
        confirm_overlap: !!same?.checked,
      }),
    });
    if (!el.isConnected) return;
    el.innerHTML = `<section class="panel"><h3>Imported · ${result.new_executions} new executions</h3><p>${esc(previewFile.name)}</p><button onclick="navigate('tags')">View tag performance</button> <button onclick="navigate('trades')">Review trades</button></section>`;
  } catch (e) {
    el.textContent = e.message;
  } finally {
    if (el.isConnected) $("#file").disabled = false;
  }
}
