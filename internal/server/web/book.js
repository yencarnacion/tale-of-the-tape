let bookEntries = [], bookTags = [];

async function bookOfCharts() {
  [bookEntries, bookTags] = await Promise.all([api('/api/v1/book'), api('/api/v1/tags')]);
  return `<h2>Book of Charts</h2><p class="muted">Keep the charts you want to remember. Save a setup, then reopen it in Polygon Charts.</p>
    <section class="panel book-panel"><h3>Save a chart</h3>
      <form id="book-form" onsubmit="event.preventDefault();saveBookChart(this)">
        <div class="toolbar book-entry-mode" role="group" aria-label="Chart entry method">
          <label><input type="radio" name="entry_mode" value="url" checked onchange="setBookEntryMode(this.form)"> Paste URL</label>
          <label><input type="radio" name="entry_mode" value="manual" onchange="setBookEntryMode(this.form)"> Enter manually</label>
        </div>
        <fieldset id="book-url-fields"><label>Polygon Charts URL<input name="url" type="url" required maxlength="4096" placeholder="http://localhost:8081/api/open-chart/AAPL/2026-02-18/0945"></label></fieldset>
        <fieldset id="book-manual-fields" class="book-manual" hidden disabled>
          <label>Ticker<input name="ticker" required maxlength="32" placeholder="AAPL" autocapitalize="characters" spellcheck="false"></label>
          <label>Date<input name="date" type="date" required></label>
          <label>Time (chart time)<input name="time" type="time" required step="60"></label>
        </fieldset>
        <div class="toolbar book-save-row"><label>Tag<input name="tag" required maxlength="100" list="book-tag-options" placeholder="Choose or type a setup tag" autocomplete="off"></label><button type="submit">Save chart</button></div>
        <datalist id="book-tag-options">${bookTagOptions()}</datalist>
        <p class="muted book-help">Tags are shared with trades. Use the time shown in Polygon Charts. Manual entries use the Polygon Charts address in <a href="#settings">Settings</a>.</p>
        <p id="book-status" role="status" aria-live="polite"></p>
      </form>
    </section>
    <section class="panel book-panel"><h3>Saved charts</h3><div class="toolbar book-filters">
      <label>Ticker<input id="book-filter-ticker" placeholder="All tickers" oninput="renderBookEntries()"></label>
      <label>Tag<select id="book-filter-tag" onchange="renderBookEntries()">${bookFilterTags()}</select></label>
      <label>Date<input id="book-filter-date" type="date" onchange="renderBookEntries()"></label>
      <button type="button" onclick="clearBookFilters()">Clear filters</button>
    </div><div id="book-list">${bookEntryList()}</div></section>`;
}

function bookTagOptions() {
  return bookTags.map(tag => `<option value="${esc(tag.name)}"></option>`).join('');
}
function bookFilterTags() {
  const used = new Set(bookEntries.map(entry => entry.tag_id));
  return '<option value="">All tags</option>' + bookTags.filter(tag => used.has(tag.id)).map(tag => `<option value="${tag.id}">${esc(tag.name)}</option>`).join('');
}
function setBookEntryMode(form) {
  const manual = form.elements.entry_mode.value === 'manual';
  $('#book-url-fields').hidden = manual;
  $('#book-url-fields').disabled = manual;
  $('#book-manual-fields').hidden = !manual;
  $('#book-manual-fields').disabled = !manual;
  form.elements[manual ? 'ticker' : 'url'].focus();
}
function bookEntryList(ticker = '', tag = '', date = '') {
  const rows = bookEntries.filter(entry => (!ticker || entry.ticker.includes(ticker.toUpperCase())) && (!tag || entry.tag_id === Number(tag)) && (!date || entry.date === date));
  if (!rows.length) return `<p class="muted">${bookEntries.length ? 'No saved charts match these filters.' : 'Your book is empty. Save your first chart above.'}</p>`;
  return `<p class="muted">${rows.length} of ${bookEntries.length} saved chart${bookEntries.length === 1 ? '' : 's'} · Newest chart date first</p>
    <div class="book-table"><table><thead><tr><th>Ticker</th><th>Date</th><th>Chart time</th><th>Tag</th><th>Chart</th></tr></thead><tbody>
    ${rows.map(entry => `<tr><td><strong>${esc(entry.ticker)}</strong></td><td>${esc(entry.date)}</td><td>${esc(entry.time || 'Full day')}</td><td><span class="tag">${esc(entry.tag)}</span></td><td><a class="button polygon-link" href="${esc(entry.url)}" target="_blank" rel="noopener noreferrer" aria-label="Open ${esc(entry.ticker)} ${esc(entry.date)} ${esc(entry.time || 'full day')} in Polygon Charts">Open chart ↗</a></td></tr>`).join('')}
    </tbody></table></div>`;
}
function renderBookEntries() {
  $('#book-list').innerHTML = bookEntryList($('#book-filter-ticker').value.trim(), $('#book-filter-tag').value, $('#book-filter-date').value);
}
function clearBookFilters() {
  for (const id of ['ticker', 'tag', 'date']) $(`#book-filter-${id}`).value = '';
  renderBookEntries();
}
async function saveBookChart(form) {
  const button = form.querySelector('button[type="submit"]'), status = form.querySelector('#book-status');
  const data = new FormData(form), payload = { tag: data.get('tag').trim() };
  if (data.get('entry_mode') === 'url') payload.url = data.get('url').trim();
  else for (const key of ['ticker', 'date', 'time']) payload[key] = data.get(key).trim();
  button.disabled = true;
  status.className = 'muted'; status.textContent = 'Saving…';
  try {
    const result = await api('/api/v1/book', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
    status.className = 'green';
    status.textContent = `${result.created ? 'Saved' : 'Already saved'}: ${result.entry.ticker} · ${result.entry.date} · ${result.entry.time || 'Full day'} · ${result.entry.tag}`;
    form.elements.url.value = ''; form.elements.ticker.value = '';
    form.elements.tag.value = result.entry.tag;
    try {
      const [entries, tags] = await Promise.all([api('/api/v1/book'), api('/api/v1/tags')]);
      if (!form.isConnected) return;
      bookEntries = entries; bookTags = tags;
      $('#book-tag-options').innerHTML = bookTagOptions();
      $('#book-filter-tag').innerHTML = bookFilterTags();
      clearBookFilters();
    } catch (error) {
      status.textContent += ` · Could not refresh the list: ${error.message}. Reload to view your saved chart.`;
    }
  } catch (error) {
    status.className = 'red'; status.textContent = error.message;
  } finally {
    button.disabled = false;
  }
}
