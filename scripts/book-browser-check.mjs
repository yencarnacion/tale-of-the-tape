// Run against a fresh test instance with a database under /tmp, never the journal.
// node scripts/book-browser-check.mjs http://127.0.0.1:3309 http://127.0.0.1:9339
import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';

const base = process.argv[2] || 'http://127.0.0.1:3309';
const debug = process.argv[3] || 'http://127.0.0.1:9339';
const settings = await fetch(`${base}/api/v1/settings`).then(r => r.json());
assert.ok(settings.storage.path.startsWith('/tmp/'), 'Browser check requires a temporary database');
assert.deepEqual(await fetch(`${base}/api/v1/book`).then(r => r.json()), [], 'Use a fresh test database');
const pages = await fetch(`${debug}/json`).then(r => r.json());
const socket = new WebSocket(pages.find(p => p.type === 'page').webSocketDebuggerUrl);
await new Promise((resolve, reject) => {
  socket.addEventListener('open', resolve, { once: true });
  socket.addEventListener('error', reject, { once: true });
});
let sequence = 0;
const pending = new Map(), errors = [];
socket.addEventListener('message', event => {
  const message = JSON.parse(event.data);
  if (message.method === 'Runtime.exceptionThrown') errors.push(message.params.exceptionDetails);
  if (!pending.has(message.id)) return;
  const { resolve, reject } = pending.get(message.id);
  pending.delete(message.id);
  if (message.error) reject(new Error(message.error.message));
  else resolve(message.result);
});
function command(method, params = {}) {
  const id = ++sequence;
  return new Promise((resolve, reject) => {
    pending.set(id, { resolve, reject });
    socket.send(JSON.stringify({ id, method, params }));
  });
}
async function evaluate(expression) {
  const result = await command('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
  if (result.exceptionDetails) throw new Error(JSON.stringify(result.exceptionDetails));
  return result.result.value;
}
async function until(expression) {
  for (let i = 0; i < 150; i++) {
    if (await evaluate(expression)) return;
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  throw new Error(`Timed out: ${expression}`);
}
try {
  await command('Runtime.enable');
  await command('Page.enable');
  await command('Emulation.setDeviceMetricsOverride', { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false });
  await command('Page.navigate', { url: `${base}/#book` });
  await until(`Boolean(document.querySelector('#book-form'))`);
  assert.match(await evaluate(`document.querySelector('#book-list').textContent`), /Your book is empty/);
  await evaluate(`(() => { const f = document.querySelector('#book-form'); f.elements.url.value = 'http://localhost:8081/chart?ticker=AAPL&date=2026-02-18&time=0945&resolution=5m&signal=sell'; f.elements.tag.value = 'Opening drive'; f.requestSubmit(); })()`);
  await until(`document.querySelectorAll('#book-list tbody tr').length === 1`);
  const link = new URL(await evaluate(`document.querySelector('#book-list a').href`));
  assert.equal(link.searchParams.get('signal'), 'sell');
  assert.equal(link.searchParams.get('resolution'), '5m');
  await evaluate(`(() => { const f = document.querySelector('#book-form'); f.elements.entry_mode.value = 'manual'; setBookEntryMode(f); f.elements.ticker.value = 'nvda'; f.elements.date.value = '2026-02-19'; f.elements.time.value = '10:15'; f.elements.tag.value = 'opening drive'; f.requestSubmit(); })()`);
  await until(`document.querySelectorAll('#book-list tbody tr').length === 2`);
  assert.equal((await fetch(`${base}/api/v1/tags`).then(r => r.json())).length, 1);
  await evaluate(`(() => { const f = document.querySelector('#book-form'); f.elements.ticker.value = 'NVDA'; f.requestSubmit(); })()`);
  await until(`document.querySelector('#book-status').textContent.startsWith('Already saved')`);
  await evaluate(`document.querySelector('#book-filter-ticker').value = 'aapl'; renderBookEntries()`);
  assert.equal(await evaluate(`document.querySelectorAll('#book-list tbody tr').length`), 1);
  await evaluate(`document.querySelector('#book-filter-date').value = '2026-02-19'; renderBookEntries()`);
  assert.match(await evaluate(`document.querySelector('#book-list').textContent`), /No saved charts/);
  await evaluate(`clearBookFilters()`);
  await evaluate(`(() => { const f = document.querySelector('#book-form'); f.elements.entry_mode.value = 'url'; setBookEntryMode(f); f.elements.url.value = 'http://localhost:8081/not-a-chart'; f.requestSubmit(); })()`);
  await until(`document.querySelector('#book-status').className === 'red'`);
  assert.equal(await evaluate(`document.querySelector('#book-form').elements.url.value`), 'http://localhost:8081/not-a-chart');
  const hostileTag = '<img src=x onerror=alert(1)>';
  await evaluate(`(() => { const f = document.querySelector('#book-form'); f.elements.url.value = 'http://localhost:8081/api/open-chart/MSFT/2026-02-20'; f.elements.tag.value = ${JSON.stringify(hostileTag)}; f.requestSubmit(); })()`);
  await until(`document.querySelectorAll('#book-list tbody tr').length === 3`);
  assert.equal(await evaluate(`document.querySelectorAll('#book-list img').length`), 0);
  assert.match(await evaluate(`document.querySelector('#book-list').textContent`), /Full day/);
  await evaluate(`document.querySelector('#book-filter-tag').value = bookEntries.find(e => e.ticker === 'AAPL').tag_id; renderBookEntries()`);
  assert.equal(await evaluate(`document.querySelectorAll('#book-list tbody tr').length`), 2);
  await command('Page.reload');
  await until(`document.querySelectorAll('#book-list tbody tr').length === 3`);
  await command('Page.navigate', { url: `${base}/#settings` });
  await until(`Boolean(document.querySelector('.tag-manager'))`);
  assert.equal(await evaluate(`document.querySelectorAll('.tag-manager button.danger').length`), 0);
  await command('Page.navigate', { url: `${base}/#book` });
  await until(`document.querySelectorAll('#book-list tbody tr').length === 3`);
  const shot = await command('Page.captureScreenshot', { format: 'png' });
  await writeFile('/tmp/tale-book-desktop.png', Buffer.from(shot.data, 'base64'));
  await command('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  assert.ok(await evaluate(`document.documentElement.scrollWidth <= innerWidth`), 'Mobile page overflows');
  const mobileShot = await command('Page.captureScreenshot', { format: 'png' });
  await writeFile('/tmp/tale-book-mobile.png', Buffer.from(mobileShot.data, 'base64'));
  assert.deepEqual(errors, []);
  console.log('Passed: URL/manual save, shared tags, duplicates, ticker/tag/date filters, validation, escaped tags, full-day links, reload, Settings protection, and mobile layout.');
} finally {
  socket.close();
}
