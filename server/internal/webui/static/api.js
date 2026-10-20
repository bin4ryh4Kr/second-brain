// Talks to the brain server this page came from. The token is kept in
// this browser's localStorage; it never leaves except as the API's bearer
// header (and on the live-update stream, which can't send headers).

const KEY = 'brain.token';

export function getToken() {
  try { return localStorage.getItem(KEY) || ''; } catch { return ''; }
}

export function setToken(t) {
  try { t ? localStorage.setItem(KEY, t) : localStorage.removeItem(KEY); } catch { /* private mode */ }
}

// Same rules as the apps: drop a "BRAIN_TOKEN=" label and invisible
// characters picked up when the token was copied out of chat or email.
export function cleanToken(raw) {
  const s = String(raw || '');
  const i = s.indexOf('BRAIN_TOKEN=');
  return (i >= 0 ? s.slice(i + 12) : s).replace(/[^A-Za-z0-9_-]/g, '');
}

export async function tokenCheck(t) {
  const d = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(t));
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, '0')).join('').slice(0, 6);
}

export class ApiError extends Error {
  constructor(status, message, body) { super(message); this.status = status; this.body = body; }
}

let onUnauthorized = () => {};
export function setUnauthorizedHandler(fn) { onUnauthorized = fn; }

export async function api(path, { method = 'GET', body, raw = false, signal } = {}) {
  const headers = { Authorization: 'Bearer ' + getToken() };
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  let res;
  try {
    res = await fetch('/api/' + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal });
  } catch (e) {
    if (e.name === 'AbortError') throw e;
    throw new ApiError(0, "Can't reach the server. Is the VPN connected?");
  }
  if (res.status === 401) {
    onUnauthorized();
    throw new ApiError(401, 'Unauthorized: check the token');
  }
  if (raw) {
    if (!res.ok) throw new ApiError(res.status, res.statusText);
    return res;
  }
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!res.ok) throw new ApiError(res.status, (data && data.error) || res.statusText || 'Request failed', data);
  return data;
}

export const get = (p, o) => api(p, o);
export const post = (p, body, o) => api(p, { ...o, method: 'POST', body: body ?? {} });
export const put = (p, body) => api(p, { method: 'PUT', body });
export const del = (p) => api(p, { method: 'DELETE' });

// Vault paths go in URLs one segment at a time ("feed/a b.md" → feed/a%20b.md).
export const enc = (path) => path.split('/').map(encodeURIComponent).join('/');

// Attachments need the token, which <img src> can't send, so they're
// fetched once and shown from a blob: URL.
const blobs = new Map();
export async function fileURL(path) {
  if (!blobs.has(path)) {
    blobs.set(path, api('files/' + enc(path), { raw: true }).then((r) => r.blob()).then((b) => URL.createObjectURL(b))
      .catch((e) => { blobs.delete(path); throw e; }));
  }
  return blobs.get(path);
}

// chat streams newline-delimited JSON events to onEvent.
export async function chat(messages, save, onEvent, signal) {
  const res = await api('chat', { method: 'POST', body: { messages, save }, raw: true, signal });
  const reader = res.body.getReader();
  const dec = new TextDecoder();
  let buf = '';
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += dec.decode(value, { stream: true });
    let i;
    while ((i = buf.indexOf('\n')) >= 0) {
      const line = buf.slice(0, i).trim();
      buf = buf.slice(i + 1);
      if (line) onEvent(JSON.parse(line));
    }
  }
}

// events keeps a live-update stream open, reconnecting after drops.
export function events(onEvent, onState) {
  let es, retry = 1000, stopped = false;
  const open = () => {
    if (stopped) return;
    es = new EventSource('/api/events?token=' + encodeURIComponent(getToken()));
    es.onopen = () => { retry = 1000; onState(true); };
    es.onerror = () => {
      onState(false);
      es.close();
      setTimeout(open, retry);
      retry = Math.min(retry * 2, 30000);
    };
    for (const t of ['note', 'run', 'sync', 'settings', 'email', 'backup']) {
      es.addEventListener(t, (e) => { try { onEvent(t, JSON.parse(e.data).data); } catch { onEvent(t, null); } });
    }
  };
  open();
  return () => { stopped = true; es && es.close(); };
}

// Reads a File as base64 for /api/capture attachments.
export function toBase64(blob) {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).split(',')[1]);
    r.onerror = () => reject(r.error);
    r.readAsDataURL(blob);
  });
}

// Shrinks photos before upload: phones take 12 MP images, and a vision
// model only needs about 1600 px.
export async function shrinkImage(file, max = 1600) {
  if (!file.type.startsWith('image/') || file.type === 'image/gif') return file;
  try {
    const bmp = await createImageBitmap(file);
    const scale = Math.min(1, max / Math.max(bmp.width, bmp.height));
    if (scale === 1 && file.size < 1.5e6) return file;
    const c = document.createElement('canvas');
    c.width = Math.round(bmp.width * scale);
    c.height = Math.round(bmp.height * scale);
    c.getContext('2d').drawImage(bmp, 0, 0, c.width, c.height);
    const blob = await new Promise((r) => c.toBlob(r, 'image/jpeg', 0.85));
    return new File([blob], file.name.replace(/\.\w+$/, '') + '.jpg', { type: 'image/jpeg' });
  } catch {
    return file;
  }
}
