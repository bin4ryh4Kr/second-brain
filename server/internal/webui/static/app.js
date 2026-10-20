// Second Brain web app: shell, routing, theme, live updates and capture.
import { api, get, post, getToken, setToken, cleanToken, tokenCheck, events, setUnauthorizedHandler, toBase64, shrinkImage } from './api.js';
import { h, clear, icon, toast, errToast, sheet, debounce } from './dom.js';
import { todayView, inboxView, notesView, noteView, editView, searchView } from './views.js';
import { chatView, agentsView, agentView, emailView, settingsView } from './views2.js';

const root = document.getElementById('app');
export const app = { inboxCount: 0, live: false, theme: null, listeners: new Set() };

const NAV = [
  ['today', 'Today', 'today'], ['inbox', 'Inbox', 'inbox'], ['notes', 'Notes', 'notes'], ['chat', 'Ask', 'chat'],
  ['agents', 'Agents', 'agents'], ['email', 'Email', 'email'], ['settings', 'Settings', 'settings'],
];
const MOBILE_NAV = ['today', 'inbox', 'chat', 'notes', 'settings'];

const ROUTES = {
  today: todayView, inbox: inboxView, notes: notesView, note: noteView, edit: editView, search: searchView,
  chat: chatView, agents: agentsView, agent: agentView, email: emailView, settings: settingsView,
};

// ---------- theme ----------

export function applyTheme(t) {
  if (!t) return;
  app.theme = t;
  const r = document.documentElement;
  for (const [k, v] of Object.entries(t.colors)) r.style.setProperty('--' + k, v);
  r.dataset.shape = t.shape;
  t.glow ? r.setAttribute('data-glow', '') : r.removeAttribute('data-glow');
  t.dark ? r.removeAttribute('data-light') : r.setAttribute('data-light', '');
  document.querySelector('meta[name=theme-color]').content = t.colors.void;
  try { localStorage.setItem('brain.theme', JSON.stringify(t)); } catch { /* ignore */ }
}

export async function loadTheme() {
  try {
    const { current, themes } = await get('themes');
    applyTheme(themes.find((t) => t.id === current) || themes[0]);
    return themes;
  } catch { return null; }
}

try { applyTheme(JSON.parse(localStorage.getItem('brain.theme'))); } catch { /* first visit */ }

// ---------- login ----------

function login(message) {
  setToken('');
  const input = h('input', { type: 'password', autocomplete: 'current-password', placeholder: 'Paste the API token', 'aria-label': 'API token' });
  const info = h('small', { class: 'muted' }, 'On the server: sudo grep BRAIN_TOKEN /etc/brain/brain.env');
  const err = h('div', { class: 'small', style: { color: 'var(--danger)', minHeight: '20px' } }, message || '');
  const show = h('button', { class: 'btn ghost small', type: 'button', onclick: () => { input.type = input.type === 'password' ? 'text' : 'password'; } }, 'Show');
  input.addEventListener('input', async () => {
    const t = cleanToken(input.value);
    info.textContent = t.length >= 10 ? `${t.length} characters · ${t.slice(0, 4)}…${t.slice(-4)} · check ${await tokenCheck(t)}` +
      (t !== input.value.trim() ? ' (extra characters removed)' : '') : 'On the server: sudo grep BRAIN_TOKEN /etc/brain/brain.env';
  });
  const code = h('input', { type: 'text', inputmode: 'numeric', autocomplete: 'one-time-code', maxlength: 7, placeholder: '123 456', 'aria-label': 'Pairing code' });
  const claim = async () => {
    const c = code.value.replace(/\D/g, '');
    if (c.length !== 6) { err.textContent = 'The pairing code has 6 digits.'; return; }
    try {
      const r = await fetch('/api/pair/claim', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code: c }) });
      const d = await r.json();
      if (!r.ok) throw new Error(d.error || 'Pairing failed');
      setToken(d.token);
      start();
    } catch (x) { err.textContent = x.message; }
  };
  const submit = async (e) => {
    e.preventDefault();
    const t = cleanToken(input.value);
    setToken(t);
    try {
      await get('status');
      start();
    } catch (x) {
      setToken('');
      err.textContent = x.status === 401 ? "That token isn't right. Compare the check code with the Mac app's Settings." : x.message;
    }
  };
  clear(root, h('div', { class: 'login' }, h('form', { class: 'card', onsubmit: submit },
    h('img', { src: '/icon-192.png', width: 56, height: 56, alt: '', style: { borderRadius: '14px' } }),
    h('h1', null, 'Second Brain'),
    h('p', { class: 'muted' }, 'Enter your API token to open your brain. It stays in this browser.'),
    h('div', { class: 'field' }, h('div', { class: 'row nowrap' }, input, show), info),
    err,
    h('button', { class: 'btn primary', type: 'submit', style: { width: '100%' } }, 'Unlock'),
    h('div', { class: 'label' }, 'Or use a pairing code'),
    h('p', { class: 'small muted', style: { marginTop: 0 } }, 'On a signed-in device: Mac app → Settings → Pair a phone, or web app → Settings → Pair a device.'),
    h('div', { class: 'row nowrap' }, code, h('button', { class: 'btn', type: 'button', onclick: claim }, 'Pair')))));
  input.focus();
}

setUnauthorizedHandler(() => { if (getToken()) login('The server rejected the saved token.'); });

// ---------- shell ----------

let main, sideNav, bottomNav, stopEvents, current = { cleanup: null, refresh: null };

function shell() {
  const navItem = (id, label, ic) => h('a', { class: 'nav-item', href: '#/' + id, 'data-nav': id }, icon(ic), label,
    id === 'inbox' ? h('span', { class: 'count hidden', 'data-count': '' }) : null);
  const search = h('input', { type: 'search', placeholder: 'Search your brain…', 'aria-label': 'Search' });
  search.addEventListener('keydown', (e) => { if (e.key === 'Enter' && search.value.trim()) location.hash = '#/search?q=' + encodeURIComponent(search.value.trim()); });
  sideNav = h('nav', { class: 'side', 'aria-label': 'Main' },
    h('div', { class: 'brand' }, h('img', { src: '/icon-192.png', alt: '' }), h('div', null, 'Second Brain', h('small', null, 'SELF-HOSTED'))),
    NAV.map(([id, label, ic]) => navItem(id, label, ic)),
    h('div', { class: 'spacer' }),
    h('div', { class: 'small faint', style: { padding: '8px 12px' }, 'data-live': '' }, '○ connecting'));
  bottomNav = h('nav', { class: 'bottom-nav', 'aria-label': 'Main' },
    MOBILE_NAV.map((id) => {
      const [, label, ic] = NAV.find((n) => n[0] === id);
      return h('button', { 'data-nav': id, onclick: () => { location.hash = '#/' + id; } }, icon(ic, 22), label,
        id === 'inbox' ? h('span', { class: 'dot hidden', 'data-count': '' }) : null);
    }));
  main = h('main', { class: 'main', id: 'main' });
  const fab = h('button', { class: 'fab', 'aria-label': 'Capture', title: 'Capture (c)', onclick: () => capture() }, icon('plus', 28));
  clear(root, h('div', { class: 'shell' }, sideNav, main), bottomNav, fab);
  root.dataset.search = '';
  app.searchInput = search;
}

export function topbar(title, ...actions) {
  const s = h('div', { class: 'search-box' }, icon('search', 16), app.searchInput);
  return h('div', { class: 'topbar' }, h('h1', null, title), s, ...actions);
}

function setActive(name) {
  const map = { note: 'notes', edit: 'notes', agent: 'agents', search: 'notes' };
  const id = map[name] || name;
  for (const el of document.querySelectorAll('[data-nav]')) el.classList.toggle('active', el.dataset.nav === id);
}

export function setInboxCount(n) {
  app.inboxCount = n;
  for (const el of document.querySelectorAll('[data-count]')) {
    el.classList.toggle('hidden', !n);
    if (el.classList.contains('count')) el.textContent = n;
  }
}

function parseHash() {
  const raw = location.hash.replace(/^#\/?/, '') || 'today';
  const [pathPart, query = ''] = raw.split('?');
  const [name, ...rest] = pathPart.split('/');
  return { name, arg: rest.length ? decodeURIComponent(rest.join('/')) : '', params: new URLSearchParams(query) };
}

async function route() {
  const { name, arg, params } = parseHash();
  if (name === 'capture') {
    history.replaceState(null, '', '#/today');
    capture({ voice: params.get('voice') === '1', shared: params.get('shared') === '1' });
    return route();
  }
  const view = ROUTES[name] || todayView;
  if (current.cleanup) current.cleanup();
  current = { cleanup: null, refresh: null };
  setActive(name);
  const box = h('div');
  clear(main, box);
  window.scrollTo(0, 0);
  try {
    const r = await view(box, arg, params);
    if (r) current = { cleanup: r.cleanup || null, refresh: r.refresh || null };
  } catch (e) {
    if (e.status !== 401) clear(box, topbar('Something went wrong'), h('div', { class: 'card' }, e.message,
      h('div', { style: { marginTop: '12px' } }, h('button', { class: 'btn', onclick: route }, icon('refresh', 16), 'Try again'))));
  }
}

// Live updates: the current view refreshes when the server reports a
// change (a note saved on the phone shows up on the laptop at once).
function startEvents() {
  if (stopEvents) stopEvents();
  const refresh = debounce((type, data) => {
    if (current.refresh) current.refresh(type, data);
    refreshCounts();
  }, 400);
  stopEvents = events((type, data) => {
    if (type === 'settings' && data && data.theme !== undefined) loadTheme();
    for (const fn of app.listeners) fn(type, data);
    refresh(type, data);
  }, (live) => {
    app.live = live;
    const el = document.querySelector('[data-live]');
    if (el) {
      el.textContent = live ? '● live' : '○ reconnecting';
      el.style.color = live ? 'var(--success)' : 'var(--faint)';
    }
  });
}

async function refreshCounts() {
  try {
    const d = await get('inbox?limit=500');
    setInboxCount(d.items.length);
  } catch { /* offline */ }
}

async function start() {
  if (!getToken()) return login();
  shell();
  loadTheme();
  startEvents();
  refreshCounts();
  await route();
}

window.addEventListener('hashchange', route);
navigator.serviceWorker?.addEventListener('message', (e) => { if (e.data && e.data.open) location.hash = e.data.open.replace(/^\/?/, ''); });
document.addEventListener('keydown', (e) => {
  const typing = /INPUT|TEXTAREA|SELECT/.test(document.activeElement?.tagName) || document.activeElement?.isContentEditable;
  if (typing || e.metaKey || e.ctrlKey || e.altKey || document.querySelector('.scrim')) return;
  if (e.key === 'c') { e.preventDefault(); capture(); }
  if (e.key === '/') { e.preventDefault(); app.searchInput?.focus(); }
});

// ---------- capture ----------

// capture opens the quick-capture sheet: text (a lone link becomes a web
// clip), photos, audio files, PDFs and voice memos recorded in the browser.
export async function capture({ voice = false, shared = false } = {}) {
  const files = [];
  const text = h('textarea', { placeholder: 'Write a thought, paste a link, or attach a photo, PDF or recording…', rows: 5 });
  const thumbs = h('div', { class: 'thumbs' });
  const picker = h('input', { type: 'file', accept: 'image/*,audio/*,application/pdf', multiple: true, class: 'hidden' });
  const camera = h('input', { type: 'file', accept: 'image/*', capture: 'environment', class: 'hidden' });
  const status = h('span', { class: 'small muted grow' });
  const recBtn = h('button', { class: 'btn', type: 'button' }, icon('mic', 16), 'Record');
  const save = h('button', { class: 'btn primary', type: 'button' }, 'Save');

  const addFiles = async (list) => {
    for (const f of list) {
      if (files.length >= 8) { toast('At most 8 attachments'); break; }
      const file = f.type.startsWith('image/') ? await shrinkImage(f) : f;
      files.push(file);
      const chip = h('div', { class: 'thumb' },
        file.type.startsWith('image/') ? h('img', { src: URL.createObjectURL(file), alt: file.name }) : h('span', null, (file.type.startsWith('audio/') ? '🎙 ' : '📄 ') + file.name),
        h('button', { class: 'icon-btn', 'aria-label': 'Remove', onclick: () => { files.splice(files.indexOf(file), 1); chip.remove(); } }, icon('x', 14)));
      thumbs.append(chip);
    }
  };
  picker.addEventListener('change', () => addFiles([...picker.files]));
  camera.addEventListener('change', () => addFiles([...camera.files]));

  // Voice memos: the browser records (WebM/Opus or MP4), the server's
  // whisper.cpp transcribes, so the phone needs nothing installed.
  let rec = null, chunks = [], timer = null;
  const stopRec = () => rec && rec.state === 'recording' && rec.stop();
  recBtn.addEventListener('click', async () => {
    if (rec && rec.state === 'recording') return stopRec();
    if (!navigator.mediaDevices?.getUserMedia) return toast('Recording needs HTTPS (see Settings → HTTPS) or this computer', 'err');
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      const type = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus'].find((t) => MediaRecorder.isTypeSupported(t)) || '';
      rec = new MediaRecorder(stream, type ? { mimeType: type } : undefined);
      chunks = [];
      rec.ondataavailable = (e) => e.data.size && chunks.push(e.data);
      rec.onstop = async () => {
        stream.getTracks().forEach((t) => t.stop());
        clearInterval(timer);
        const mime = (rec.mimeType || 'audio/webm').split(';')[0];
        const ext = mime.includes('mp4') ? 'm4a' : mime.includes('ogg') ? 'ogg' : 'webm';
        await addFiles([new File(chunks, `Voice memo.${ext}`, { type: mime })]);
        clear(recBtn, icon('mic', 16), 'Record');
        status.textContent = '';
      };
      rec.start();
      const t0 = Date.now();
      clear(recBtn, icon('stop', 16), 'Stop');
      timer = setInterval(() => { status.innerHTML = ''; status.append(h('span', { class: 'rec pulse' }, '● '), `Recording ${Math.round((Date.now() - t0) / 1000)}s`); }, 500);
    } catch (e) {
      toast("Couldn't use the microphone: " + e.message, 'err');
    }
  });

  save.addEventListener('click', async () => {
    stopRec();
    const t = text.value.trim();
    if (!t && !files.length) return toast('Nothing to save');
    save.disabled = true;
    status.textContent = files.length ? 'Uploading…' : 'Saving…';
    try {
      const attachments = await Promise.all(files.map(async (f) => ({ name: f.name, type: f.type, data: await toBase64(f) })));
      const n = await post('capture', { text: t, source: 'web', attachments });
      close();
      toast(n.path.startsWith('clips/') ? 'Clipped: the page is being read' : files.length ? 'Saved: attachments are being processed' : 'Saved to inbox', 'ok');
    } catch (e) {
      errToast(e);
      save.disabled = false;
      status.textContent = '';
    }
  });

  const drop = h('div', { class: 'drop small' }, 'Drop photos, recordings or PDFs here');
  for (const ev of ['dragenter', 'dragover']) drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.add('over'); });
  for (const ev of ['dragleave', 'drop']) drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.remove('over'); });
  drop.addEventListener('drop', (e) => addFiles([...e.dataTransfer.files]));
  text.addEventListener('paste', (e) => { const f = [...(e.clipboardData?.files || [])]; if (f.length) { e.preventDefault(); addFiles(f); } });
  text.addEventListener('keydown', (e) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) save.click(); });

  const close = sheet('Capture', text, thumbs,
    h('div', { class: 'row', style: { margin: '10px 0' } },
      h('button', { class: 'btn', type: 'button', onclick: () => camera.click() }, icon('image', 16), 'Photo'),
      h('button', { class: 'btn', type: 'button', onclick: () => picker.click() }, icon('file', 16), 'File'),
      recBtn, picker, camera),
    matchMedia('(pointer: fine)').matches ? drop : null,
    h('div', { class: 'row', style: { marginTop: '12px' } }, status, save),
    h('p', { class: 'small faint' }, 'A link on its own is saved as a web clip: the server reads and summarizes the page (or PDF).'));
  setTimeout(() => text.focus(), 50);

  if (shared) {
    try {
      const cache = await caches.open('share');
      const meta = await (await cache.match('/shared/meta'))?.json();
      if (meta) {
        text.value = [meta.title, meta.text, meta.url].filter(Boolean).filter((v, i, a) => a.indexOf(v) === i).join('\n').trim();
        // A shared page is usually "title + url": keep just the URL so it clips.
        if (meta.url) text.value = meta.url;
        else { const m = text.value.match(/https?:\/\/\S+/); if (m && text.value.replace(m[0], '').trim().length < 120) text.value = m[0]; }
        const got = [];
        for (const k of meta.files) {
          const r = await cache.match(k);
          if (r) got.push(new File([await r.blob()], decodeURIComponent(r.headers.get('X-Name') || 'file'), { type: r.headers.get('Content-Type') || '' }));
        }
        await addFiles(got);
      }
      await caches.delete('share');
    } catch { /* nothing shared */ }
  }
  if (voice) recBtn.click();
}

// ---------- boot ----------

if ('serviceWorker' in navigator && window.isSecureContext) {
  navigator.serviceWorker.register('/sw.js').catch(() => {});
}
start();
