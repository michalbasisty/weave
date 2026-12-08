#!/usr/bin/env node
// A browser smoke test for the hosted panel. It builds weave, copies test/fixture to
// a temp repo, adds the capability spec next to this file, starts `weave serve`, and
// drives headless Chrome over CDP. No packages; needs Node 22+ (global WebSocket) and
// Chrome, Chromium or Edge.
//
//   node test/ui/panel.mjs           check and clean up
//   node test/ui/panel.mjs --keep    keep the temp repo and screenshots
//   node test/ui/panel.mjs --shots   save screenshots into the temp dir
//   node test/ui/panel.mjs --out DIR save the screenshots the README shows into DIR
//
// Exit 1 on the first failed check; every check prints a line either way.

import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(here, '..', '..');
const flags = new Set(process.argv.slice(2));
const keep = flags.has('--keep');
const outAt = process.argv.indexOf('--out');
const outDir = outAt > 0 ? path.resolve(process.argv[outAt + 1]) : '';
const shots = flags.has('--shots') || keep || !!outDir;

if (typeof WebSocket === 'undefined') {
  console.error('needs Node 22+ (global WebSocket)');
  process.exit(1);
}

const sleep = ms => new Promise(r => setTimeout(r, ms));
let failures = 0;
const check = (name, ok, detail = '') => {
  if (ok) console.log('  ok   ' + name);
  else { failures++; console.log('  FAIL ' + name + (detail ? ': ' + detail : '')); }
};

function freePort() {
  return new Promise((resolve, reject) => {
    const s = net.createServer();
    s.on('error', reject);
    s.listen(0, '127.0.0.1', () => {
      const port = s.address().port;
      s.close(() => resolve(port));
    });
  });
}

function chromePath() {
  const candidates = [
    process.env.CHROME,
    'C:/Program Files/Google/Chrome/Application/chrome.exe',
    'C:/Program Files (x86)/Google/Chrome/Application/chrome.exe',
    'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
    'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
  ].filter(Boolean);
  const hit = candidates.find(p => fs.existsSync(p));
  if (!hit) throw new Error('Chrome not found; set CHROME to the executable');
  return hit;
}

function killTree(child) {
  if (!child || child.exitCode !== null) return;
  try {
    if (process.platform === 'win32') {
      execFileSync('taskkill', ['/PID', String(child.pid), '/T', '/F'], { stdio: 'ignore' });
    } else {
      child.kill('SIGKILL');
    }
  } catch { /* already gone */ }
}

class Page {
  static async connect(url) {
    const ws = new WebSocket(url);
    const page = new Page(ws);
    await new Promise((resolve, reject) => {
      ws.onopen = resolve;
      ws.onerror = reject;
    });
    return page;
  }

  constructor(ws) {
    this.ws = ws;
    this.id = 0;
    this.pending = new Map();
    this.errors = [];
    ws.onmessage = e => {
      const m = JSON.parse(e.data);
      if (m.id && this.pending.has(m.id)) {
        this.pending.get(m.id)(m);
        this.pending.delete(m.id);
      } else if (m.method === 'Runtime.exceptionThrown') {
        this.errors.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
      }
    };
  }

  send(method, params = {}) {
    return new Promise(resolve => {
      const id = ++this.id;
      this.pending.set(id, resolve);
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }

  async eval(expression) {
    const r = await this.send('Runtime.evaluate', { expression, returnByValue: true });
    if (r.result?.exceptionDetails) {
      throw new Error(r.result.exceptionDetails.exception?.description || r.result.exceptionDetails.text);
    }
    return r.result?.result?.value;
  }

  async waitFor(expression, ms = 8000) {
    const end = Date.now() + ms;
    while (Date.now() < end) {
      try {
        if (await this.eval(expression)) return true;
      } catch { /* navigation or a missing node: keep waiting */ }
      await sleep(120);
    }
    return false;
  }

  async shot(file) {
    const r = await this.send('Page.captureScreenshot', { format: 'png' });
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, Buffer.from(r.result.data, 'base64'));
  }
}

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'weave-ui-'));
let serve = null;
let chrome = null;
let page = null;

try {
  console.log('panel smoke: building');
  const bin = path.join(tmp, process.platform === 'win32' ? 'weave.exe' : 'weave');
  execFileSync('go', ['build', '-o', bin, './cmd/weave'], { cwd: repo, stdio: 'inherit' });

  const root = path.join(tmp, 'repo');
  fs.cpSync(path.join(repo, 'test', 'fixture'), root, { recursive: true });
  fs.rmSync(path.join(root, '.weave'), { recursive: true, force: true });
  const capDir = path.join(root, 'specs', 'capabilities', 'orders');
  fs.mkdirSync(capDir, { recursive: true });
  fs.copyFileSync(path.join(here, 'orders-spec.md'), path.join(capDir, 'spec.md'));

  const port = await freePort();
  serve = spawn(bin, ['serve', '--no-open', '--root', root, '--port', String(port)], { cwd: root, stdio: ['ignore', 'pipe', 'pipe'] });
  let out = '';
  serve.stdout.on('data', d => { out += d; });
  serve.stderr.on('data', d => { out += d; });
  let token = '';
  const tokenEnd = Date.now() + 20000;
  while (!token && Date.now() < tokenEnd) {
    const m = out.match(/t=([a-f0-9]+)/);
    if (m) token = m[1];
    else await sleep(100);
  }
  if (!token) throw new Error('serve did not print a token:\n' + out);

  const dbg = await freePort();
  chrome = spawn(chromePath(), [
    '--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
    `--remote-debugging-port=${dbg}`, `--user-data-dir=${path.join(tmp, 'chrome')}`,
    '--window-size=1400,900', 'about:blank',
  ], { stdio: 'ignore' });

  let target = null;
  const debugEnd = Date.now() + 20000;
  while (!target && Date.now() < debugEnd) {
    try {
      const list = await (await fetch(`http://127.0.0.1:${dbg}/json/list`)).json();
      target = list.find(t => t.type === 'page');
    } catch { /* not listening yet */ }
    if (!target) await sleep(150);
  }
  if (!target) throw new Error('Chrome did not expose a page');

  page = await Page.connect(target.webSocketDebuggerUrl);
  await page.send('Runtime.enable');
  await page.send('Page.enable');
  await page.send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value: 'light' }] });

  const base = `http://127.0.0.1:${port}/?t=${token}`;
  const go = async hash => {
    await page.send('Page.navigate', { url: base + hash });
    await sleep(600);
  };

  // ---- The map itself, for the README: Today, an endpoint's line, the gate's list
  if (shots) {
    const shotDir = outDir || tmp;
    await go('#today');
    await page.waitFor(`!!document.querySelector('#detail h1, #detail .intro')`);
    await page.shot(path.join(shotDir, 'today.png'));
    await go('#node/endpoint%3AGET%20%2Fapi%2Fv1%2Forders');
    await page.waitFor(`!!document.querySelector('#detail .item')`);
    await page.shot(path.join(shotDir, 'endpoint.png'));
    await go('#checks');
    await page.waitFor(`!!document.querySelector('#list .lhead')`);
    await page.shot(path.join(shotDir, 'checks.png'));
  }

  // ---- Specs: menu place, views table, owner, rendered spec page
  await go('#specs');
  check('Specs opens', await page.waitFor(`!!document.querySelector('#wfullview .wcaps a.wcname')`));
  check('menu is Overview, the four lines, Checks, Changes, Specs, Learnings, Wiki, Live', await page.eval(
    `[...document.querySelectorAll('#tabs a')].map(a => a.textContent.replace(/\\d+$/, '')).join(',') === 'Overview,Screens,Endpoints,Modules,Tables,Checks,Changes,Specs,Learnings,Wiki,Live'`));
  await go('#learnings');
  check('Learnings opens with a way to start', await page.waitFor(`!!document.querySelector('#wfullview .wlearnpage .wempty, #wfullview .wlearnpage .wlearn')`));
  await go('#specs');
  await page.waitFor(`!!document.querySelector('#wfullview .wcaps a.wcname')`);
  check('Specs takes the full width', await page.eval(`document.querySelector('#main').classList.contains('wfull')`));
  check('Views table lists the screen', await page.eval(`document.querySelectorAll('.wviewtable tbody tr').length >= 1`));
  check('Views row names the owning spec', await page.eval(
    `[...document.querySelectorAll('.wviewtable .wvspec a')].some(a => a.textContent === 'orders')`));
  check('screen link points at the map node', await page.eval(
    `[...document.querySelectorAll('.wviewtable .wvname a')].some(a => a.getAttribute('href').startsWith('#node/page'))`));

  // Global search must leave both full-width places, not render behind them.
  for (const hash of ['#specs', '#wiki']) {
    await go(hash);
    await page.eval(`(() => { const q=document.querySelector('#q'); q.value='orders'; q.dispatchEvent(new Event('input',{bubbles:true})); })()`);
    check('search reveals map from ' + hash, await page.waitFor(
      `location.hash === '#search' && !document.querySelector('#main').classList.contains('wfull') && document.querySelectorAll('#list .row').length > 0`));
  }
  await go('#specs');
  await page.waitFor(`!!document.querySelector('.wcaps a.wcname')`);

  await page.eval(`document.querySelector('.wcaps a.wcname').click()`);
  check('capability opens as a page', await page.waitFor(`!!document.querySelector('.specdoc h1')`));
  check('spec page has its title', await page.eval(`document.querySelector('.specdoc h1').textContent.includes('Capability: orders')`));
  check('spec page renders the Parts table', await page.eval(`!!document.querySelector('.specdoc table')`));
  check('spec page has a raw link', await page.eval(`!!document.querySelector('.wspecbar .wopen')`));
  check('spec page offers edit', await page.eval(
    `[...document.querySelectorAll('.wspecbar .wopen')].some(b => b.textContent === 'edit')`));
  if (shots) await page.shot(path.join(outDir || tmp, 'spec-page.png'));

  await page.eval(`[...document.querySelectorAll('.wspecbar .wopen')].find(b => b.textContent === 'edit').click()`);
  check('edit opens the Markdown', await page.waitFor(`!!document.querySelector('.wspecedit')`));
  await page.eval(`(() => {
    window.__confirms=0; window.confirm=()=>{window.__confirms++;return false};
    const t=document.querySelector('.wspecedit'); t.value+='\\nDraft'; t.dispatchEvent(new Event('input',{bubbles:true}));
  })()`);
  check('editor marks unsaved changes', await page.eval(`document.querySelector('.wspecstatus').textContent.includes('Unsaved')`));
  const draftRoute = await page.eval(`location.hash`);
  const remainsDraft = `!!document.querySelector('.wspecedit') && document.querySelector('.wspecedit').value.endsWith('Draft') && location.hash===${JSON.stringify(draftRoute)} && document.activeElement===document.querySelector('.wspecedit')`;
  for (const [name, action] of [
    ['Cancel', `document.querySelector('.wspecbar .wopen').click()`],
    ['sidebar', `document.querySelector('#tabs a[href="#today"]').click()`],
    ['hash', `location.hash='#checks'`],
    ['search', `(() => {const q=document.querySelector('#q');q.value='orders';q.dispatchEvent(new Event('input',{bubbles:true}));})()`],
  ]) {
    const before = await page.eval(`window.__confirms`);
    await page.eval(action);
    await sleep(200);
    check('declined ' + name + ' preserves draft, route and focus', await page.eval(remainsDraft));
    check(name + ' asks only once', await page.eval(`window.__confirms===${before + 1}`));
  }
  check('dirty editor protects beforeunload', await page.eval(`(() => { const e=new Event('beforeunload',{cancelable:true});window.dispatchEvent(e);return e.defaultPrevented; })()`));
  // Replace the current entry with a prior map route, then push the editor route;
  // exercise a real history traversal rather than only assigning the hash.
  await page.eval(`history.replaceState(null,'','#today');history.pushState(null,'',${JSON.stringify(draftRoute)});history.back()`);
  await sleep(350);
  check('declined history back restores editor route', await page.eval(remainsDraft));
  await page.eval(`history.forward()`);
  await sleep(250);
  check('history forward keeps protected draft', await page.eval(remainsDraft));
  // A second option simulates a registered project without navigating outside the fixture.
  await page.eval(`(() => {
    const p=document.querySelector('#proj');p.innerHTML='<option value="0" selected>Current</option><option value="1">Other</option>';
    p.value='1';p.dispatchEvent(new Event('change',{bubbles:true}));
  })()`);
  check('declined project switch restores selector and draft', await page.eval(`document.querySelector('#proj').value==='0' && (${remainsDraft})`));
  await page.eval(`(() => {
    const t = document.querySelector('.wspecedit');
    t.value += '\\n## Smoke\\n\\nEdited in the panel.\\n';
    t.dispatchEvent(new Event('input',{bubbles:true}));
    document.querySelector('.wspecbar .wmark').click();
    return 'ok';
  })()`);
  check('save renders the new text', await page.waitFor(
    `!!document.querySelector('.specdoc') && document.querySelector('.specdoc').innerText.includes('Edited in the panel.')`));
  const specFile = fs.readFileSync(path.join(root, 'specs', 'capabilities', 'orders', 'spec.md'), 'utf8');
  check('save writes spec.md', specFile.includes('Edited in the panel.'));
  check('saved editor no longer protects beforeunload', await page.eval(`(() => {const e=new Event('beforeunload',{cancelable:true});window.dispatchEvent(e);return !e.defaultPrevented;})()`));
  if (shots) await page.shot(path.join(outDir || tmp, 'spec-edited.png'));

  await page.eval(`document.querySelector('.wback').click()`);
  check('back returns to the list', await page.waitFor(`!!document.querySelector('.wcaps a.wcname')`));

  // ---- Check: the gate runs and its output lands in the dock
  await page.eval(`document.querySelector('.wgate').click()`);
  check('Check shows the gate verdict', await page.waitFor(
    `[...document.querySelectorAll('.wpane')].some(p => p.dataset.on === '1' && /Exit \\d/.test(p.innerText))`));
  check('Check opens the dock', await page.eval(`document.querySelector('.wdialog').open`));
  await page.eval(`document.querySelector('#tabs a[href="#today"]').click()`);
  check('returning Overview neutralizes stale static verdict', await page.waitFor(
    `!!document.querySelector('#detail .wmapstale') && !document.querySelector('#detail .hero .status') && [...document.querySelectorAll('.wmapstale button')].some(b=>b.textContent==='Refresh map')`));
  await page.eval(`location.hash='#checks'`);
  check('Checks labels its static verdict stale', await page.waitFor(
    `!!document.querySelector('#detail .wmapstale') && (!document.querySelector('[data-snapshot-gate]') || document.querySelector('[data-snapshot-gate]').textContent.includes('Stale snapshot verdict'))`));
  // Refresh uses the same discard guard; decline must not silently reload the editor.
  await page.eval(`location.hash='#specs/orders'`);
  await page.waitFor(`!!document.querySelector('.specdoc')`);
  await page.eval(`[...document.querySelectorAll('.wspecbar .wopen')].find(b=>b.textContent==='edit').click()`);
  await page.eval(`(() => {const t=document.querySelector('.wspecedit');t.value+='\\nRefresh draft';t.dispatchEvent(new Event('input',{bubbles:true}));document.querySelector('.wmapstale button').click();})()`);
  check('Refresh map respects dirty editor', await page.eval(`!!document.querySelector('.wspecedit') && document.querySelector('.wspecedit').value.endsWith('Refresh draft')`));
  await page.eval(`window.confirm=()=>true;document.querySelector('.wspecbar .wopen').click()`);
  check('accepted discard returns to spec', await page.waitFor(`!!document.querySelector('.specdoc') && !document.querySelector('.wspecedit')`));

  // Exercise the quiet no-baseline state independently of the fixture's git history.
  await page.eval(`(() => {
    const original=window.fetch; window.__marked=false;window.__markFail=true;
    window.fetch=(url,options)=>{
      if(String(url)==='api/review')return Promise.resolve({json:()=>Promise.resolve({files:0,commits:0,mark:window.__marked?'abcdef1234':''})});
      if(String(url)==='api/review/mark'){
        if(window.__markFail)return Promise.reject(new Error('offline'));
        window.__marked=true;return Promise.resolve({json:()=>Promise.resolve({marked:true})});
      }
      return original(url,options);
    };
    location.hash='#checks';
  })()`);
  await sleep(150);
  await page.eval(`location.hash='#today'`);
  check('quiet baseline offers Mark reviewed', await page.waitFor(`!!document.querySelector('.wreviewslot .wmark')`));
  await page.eval(`document.querySelector('.wreviewslot .wmark').click()`);
  check('failed baseline mark is retryable', await page.waitFor(`!!document.querySelector('.wreviewslot .wmark:not(:disabled)') && document.querySelector('.wreviewslot .wmark').textContent.includes('retry')`));
  await page.eval(`window.__markFail=false;document.querySelector('.wreviewslot .wmark').click()`);
  check('baseline mark succeeds', await page.waitFor(`window.__marked && document.querySelector('.wreviewslot').textContent.includes('nothing new since abcdef1')`));

  // Confidence is tested in-memory: the source fixture intentionally stays exact.
  await page.eval(`(() => {
    const edge=D.projects[0].edges.find(e=>e[2]==='calls' && e[0]==='page:/orders');
    window.__inferredEdge=edge.slice();edge[3]='inferred';load(0);location.hash=enc(edge[0]);
  })()`);
  check('inferred edge labels diagram refs and transitive reach', await page.waitFor(
    `(() => {const api=document.querySelector('.stop[data-lane="api"]');const module=document.querySelector('.stop[data-lane="module"]');return api?.textContent.includes('inferred') && module?.textContent.includes('inferred');})()`));
  check('confidence retained in direct refs', await page.eval(`ref(window.__inferredEdge[1]).includes('inferred')`));
  await page.eval(`(() => {
    const s=D.projects[0],a=window.__inferredEdge;
    const module=s.edges.find(e=>e[0]===a[1] && e[2]==='in_module')[1];
    const b='endpoint:GET /synthetic-exact';
    s.nodes.push({i:b,k:'endpoint',n:'GET /synthetic-exact'});
    s.edges.push([a[0],b,'calls','exact'],[b,module,'in_module','exact']);
    load(0);location.hash=enc(a[0]);
  })()`);
  check('shared module does not make inferred direct call exact', await page.waitFor(
    `(() => {const a=document.querySelector('.stop[data-lane="api"] a[data-go="'+window.__inferredEdge[1]+'"]');return a?.textContent.includes('inferred');})()`));
  check('valid exact downstream alternative wins for shared module', await page.eval(
    `!document.querySelector('.stop[data-lane="module"]').textContent.includes('inferred')`));

  // ---- File: a path chip opens a window in the same dock
  await page.eval(`document.querySelector('.wdialog').close()`);
  await go('#node/page%3A%2Forders');
  check('page detail offers open', await page.waitFor(`!!document.querySelector('.path + .wopen')`));
  check('page detail links to VS Code and Cursor', await page.eval(
    `(() => { const h = [...document.querySelectorAll('a.openin')].map(a => a.getAttribute('href')); return h.length === 2 && h[0].startsWith('vscode://file/') && h[1].startsWith('cursor://file/') && h[0].includes('Orders.tsx') })()`));
  await page.eval(`document.querySelector('.path + .wopen').click()`);
  check('File shows the file window', await page.waitFor(`document.querySelector('.wdialog').open && !!document.querySelector('.wpane[data-on="1"] pre')`));
  check('File names the path', await page.eval(`document.querySelector('.wdialog b').textContent.endsWith('Orders.tsx')`));
  await page.eval(`document.querySelector('.wdialog').close()`);

  // ---- Wiki: built and shown in place
  await page.eval(`document.querySelector('#tabs a[href="#wiki"]').click()`);
  check('Wiki renders in the page', await page.waitFor(
    `!!document.querySelector('.wwikiframe') && !!document.querySelector('.wwikiframe').contentDocument.title`, 30000));
  check('Wiki marks the menu', await page.eval(
    `document.querySelector('#tabs a[href="#wiki"]').getAttribute('aria-current') === 'page'`));
  if (shots) await page.shot(path.join(outDir || tmp, 'wiki.png'));

  // ---- Tick: the write path rewrites tasks.md
  await page.eval(`document.querySelector('#tabs a[href="#specs"]').click()`);
  await page.waitFor(`!!document.querySelector('#wfullview .wtick[aria-pressed="false"]')`);
  const task = await page.eval(`document.querySelector('#wfullview .wtick[aria-pressed="false"]').dataset.task`);
  const sel = `[data-task=${JSON.stringify(task)}]`;
  await page.eval(`document.querySelector('#wfullview .wtick${sel}').click()`);
  check('tick flips in the panel', await page.waitFor(`!!document.querySelector('#wfullview .wtick${sel}[aria-pressed="true"]')`));
  const taskID = String(task).split(' ').pop();
  const tasksFile = fs.readFileSync(path.join(root, 'specs', 'changes', '2026-01-01-orders', 'tasks.md'), 'utf8');
  check('tick rewrites tasks.md', new RegExp(`- \\[x\\] ${taskID}\\b`).test(tasksFile), tasksFile.trim());
  if (shots) await page.shot(path.join(outDir || tmp, 'specs.png'));

  // Even the initial automatic check must not leave a contradictory fresh hero.
  await page.send('Page.addScriptToEvaluateOnNewDocument', { source: `
    const originalFetch=window.fetch;
    const checkExit=Number(new URL(location.href).searchParams.get('mockCheckExit') ?? 1);
    window.fetch=(url,options)=>String(url)==='api/check'
      ? Promise.resolve({json:()=>Promise.resolve({exit:checkExit,output:'Synthetic check exit '+checkExit})})
      : originalFetch(url,options);
  ` });
  await go('#today');
  check('initial failed check neutralizes generated gate verdict', await page.waitFor(
    `document.querySelector('#wgate-text').textContent==='contract broken' && !!document.querySelector('.wmapstale') && !document.querySelector('.hero .status')`));

  for (const [code, pill, verdict] of [
    [0, 'checked ', 'every call matches an endpoint.'],
    [1, 'contract broken', 'the contract is broken.'],
    [2, 'check could not run', 'check could not run.'],
  ]) {
    await page.send('Page.navigate', { url: base + '&mockCheckExit=' + code + '#today' });
    check('initial check exit ' + code + ' has correct status', await page.waitFor(
      `document.querySelector('#wgate-text')?.textContent.startsWith(${JSON.stringify(pill)})`));
    await page.eval(`document.querySelector('.wgate').click()`);
    check('check exit ' + code + ' has correct dock verdict', await page.waitFor(
      `document.querySelector('.wdialog').open && document.querySelector('.wpane[data-on="1"] p')?.textContent===${JSON.stringify('Exit ' + code + ' — ' + verdict)}`));
    check('check exit ' + code + ' preserves stale map messaging', await page.eval(
      `!!document.querySelector('.wmapstale') && !document.querySelector('.hero .status')`));
    if (code === 2) check('exit 2 is not presented as a contract failure', await page.eval(
      `!document.querySelector('.wpane[data-on="1"]').textContent.includes('contract is broken') && !document.querySelector('#wdot').classList.contains('bad')`));
  }

  if (page.errors.length) {
    failures++;
    console.log('  FAIL page errors: ' + page.errors.join(' | '));
  }
} catch (err) {
  failures++;
  console.error('  FAIL ' + (err?.stack || err));
} finally {
  killTree(chrome);
  killTree(serve);
  if (keep) {
    console.log('kept ' + tmp);
  } else {
    await sleep(300);
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}

console.log(failures === 0 ? 'panel smoke: ok' : `panel smoke: ${failures} failed`);
process.exit(failures === 0 ? 0 : 1);
