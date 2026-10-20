// Views: Ask (chat), Agents, Email and Settings.
import { get, post, put, enc, chat, getToken, setToken, tokenCheck, toBase64, shrinkImage } from './api.js';
import { h, clear, icon, toast, errToast, sheet, ago, when } from './dom.js';
import { render } from './md.js';
import { topbar, applyTheme, app } from './app.js';
import { hydrate, noteHref, runRow } from './views.js';

// ---------- Ask ----------

const chatState = { messages: [], save: false }; // survives switching tabs

export async function chatView(box) {
  const log = h('div', { class: 'chat' });
  const input = h('textarea', { rows: 1, placeholder: 'Ask your brain…', 'aria-label': 'Message' });
  const photo = h('input', { type: 'file', accept: 'image/*', class: 'hidden' });
  const attached = h('div', { class: 'thumbs' });
  let images = [];
  let controller = null;
  const send = h('button', { class: 'btn primary', 'aria-label': 'Send' }, icon('send', 16));
  const saveToggle = h('label', { class: 'switch small', style: { margin: 0 } }, h('input', { type: 'checkbox', checked: chatState.save }), 'Save to notes');
  saveToggle.querySelector('input').addEventListener('change', (e) => { chatState.save = e.target.checked; });

  const bubble = (m) => {
    const el = h('div', { class: 'msg ' + m.role });
    for (const img of m.images || []) el.append(h('img', { src: 'data:image/jpeg;base64,' + img, alt: 'attached photo' }));
    if (m.role === 'assistant') {
      const md = h('div', { class: 'md', html: render(m.content || '…') });
      el.append(md);
      hydrate(md, '');
      if (m.sources?.length) el.append(h('div', { class: 'chips', style: { marginTop: '8px' } },
        m.sources.map((s) => h('a', { class: 'chip', href: noteHref(s.path) }, s.title))));
      if (m.saved) el.append(h('a', { class: 'small', href: noteHref(m.saved) }, 'Saved ↗'));
    } else el.append(m.content);
    return el;
  };
  const draw = () => {
    clear(log, chatState.messages.length ? chatState.messages.map(bubble)
      : h('div', { class: 'card empty' }, 'Ask anything. Answers come from your notes, with links to the ones used. Attach a photo to ask about it.'));
    window.scrollTo(0, document.body.scrollHeight);
  };
  const submit = async () => {
    const text = input.value.trim();
    if (controller) { controller.abort(); return; }
    if (!text && !images.length) return;
    chatState.messages.push({ role: 'user', content: text, images });
    const answer = { role: 'assistant', content: '' };
    chatState.messages.push(answer);
    input.value = '';
    images = [];
    clear(attached);
    draw();
    const live = log.lastChild.querySelector('.md');
    controller = new AbortController();
    clear(send, icon('stop', 16));
    try {
      await chat(chatState.messages.slice(0, -1).map(({ role, content, images: im }) => ({ role, content, images: im })), chatState.save, (e) => {
        if (e.delta) { answer.content += e.delta; live.innerHTML = render(answer.content); window.scrollTo(0, document.body.scrollHeight); }
        if (e.error) throw new Error(e.error);
        if (e.done) { answer.content = e.answer || answer.content; answer.sources = e.sources; answer.saved = e.saved; }
      }, controller.signal);
    } catch (e) {
      if (e.name !== 'AbortError') answer.content += `\n\n_⚠️ ${e.message}_`;
    }
    controller = null;
    clear(send, icon('send', 16));
    draw();
  };
  send.addEventListener('click', submit);
  input.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); submit(); } });
  input.addEventListener('input', () => { input.style.height = 'auto'; input.style.height = Math.min(input.scrollHeight, 200) + 'px'; });
  photo.addEventListener('change', async () => {
    for (const f of photo.files) {
      const img = await shrinkImage(f, 1280);
      const b64 = await toBase64(img);
      images.push(b64);
      attached.append(h('div', { class: 'thumb' }, h('img', { src: 'data:image/jpeg;base64,' + b64, alt: '' })));
    }
  });
  clear(box, topbar('Ask', h('button', { class: 'btn ghost small', onclick: () => { chatState.messages = []; draw(); } }, 'New chat')),
    log,
    h('div', { class: 'composer' }, attached, h('div', { class: 'box' },
      h('button', { class: 'icon-btn', 'aria-label': 'Attach photo', title: 'Attach photo', onclick: () => photo.click() }, icon('image')),
      input, send, photo), h('div', { class: 'row', style: { marginTop: '6px' } }, saveToggle)));
  draw();
  input.focus();
  return { cleanup: () => controller && controller.abort() };
}

// ---------- Agents ----------

export async function agentsView(box) {
  const load = async () => {
    const [agents, runs] = await Promise.all([get('agents'), get('runs?limit=25')]);
    clear(box, topbar('Agents', h('a', { class: 'btn small', href: '#/agent/' }, icon('plus', 14), 'New agent')),
      h('p', { class: 'muted small', style: { marginTop: '-8px' } }, 'Agents run on the server on a schedule, one at a time. Each one is a note in agents/.'),
      h('div', { class: 'grid' }, agents.map(agentCard)),
      h('div', { class: 'label' }, 'Recent runs'),
      h('div', { class: 'card list' }, runs.length ? runs.map(runRow) : h('div', { class: 'empty' }, 'No runs yet')));
  };
  const agentCard = (a) => {
    const state = a.error ? h('span', { class: 'chip err' }, 'config error')
      : a.running ? h('span', { class: 'chip accent' }, h('span', { class: 'spinner', style: { width: '10px', height: '10px' } }), 'running')
        : a.queued ? h('span', { class: 'chip warn' }, 'queued') : a.enabled ? h('span', { class: 'chip ok' }, 'on') : h('span', { class: 'chip' }, 'paused');
    return h('div', { class: 'card' },
      h('div', { class: 'row nowrap' }, h('a', { class: 'grow', href: '#/agent/' + encodeURIComponent(a.path), style: { color: 'var(--text)' } }, h('b', null, a.name)), state),
      h('div', { class: 'small muted', style: { margin: '6px 0 10px' } }, `${a.kind || '?'} · ${a.at ? 'daily at ' + a.at : 'every ' + (a.every || '?')} · last ${ago(a.last_run)}` +
        (a.enabled && !a.error ? ` · next ${ago(a.next_run)}` : '')),
      a.error ? h('div', { class: 'small', style: { color: 'var(--danger)', marginBottom: '8px' } }, a.error) : null,
      h('div', { class: 'row' },
        h('button', { class: 'btn small', disabled: a.running || a.queued || !!a.error, onclick: async () => {
          try { await post('agents/run', { agent: a.path }); toast(a.name + ' queued', 'ok'); load(); } catch (e) { errToast(e); }
        } }, icon('play', 14), 'Run now'),
        h('a', { class: 'btn ghost small', href: '#/agent/' + encodeURIComponent(a.path) }, icon('edit', 14), 'Edit')));
  };
  await load();
  return { refresh: (t) => { if (t === 'run' || t === 'note') load(); } };
}

const KINDS = {
  research: 'Research: reads RSS/news feeds and writes a briefing per new article',
  muse: 'Muse: reads your recent notes and proposes ideas',
  prompt: 'Prompt: follows your instructions over notes found by a search',
  briefing: 'Briefing: a morning summary of new notes, email, inbox and tasks',
};

export async function agentView(box, path) {
  let note = { path: '', title: '', tags: ['agent'], body: '', meta: { kind: 'prompt', every: 'daily', enabled: false } };
  if (path) note = (await get('notes/' + enc(path))).note;
  const m = note.meta || {};
  const name = h('input', { type: 'text', value: note.title, placeholder: 'e.g. Competitor Watch' });
  const kind = h('select', null, Object.entries(KINDS).map(([k, label]) => h('option', { value: k, selected: k === m.kind ? true : undefined }, label)));
  const enabled = h('input', { type: 'checkbox', checked: m.enabled !== false });
  const timing = h('select', null, h('option', { value: 'every' }, 'Every…'), h('option', { value: 'at' }, 'Daily at…'));
  timing.value = m.at ? 'at' : 'every';
  const every = h('input', { type: 'text', value: m.every || '6h', placeholder: '30m, 2h, 1d, daily, weekly' });
  const at = h('input', { type: 'time', value: m.at || '07:00' });
  const sources = h('textarea', { rows: 5, value: (m.sources || []).join('\n'), placeholder: 'One RSS/Atom feed URL per line' });
  const maxItems = h('input', { type: 'number', min: 1, max: 20, value: m.max_items ?? 3 });
  const lookback = h('input', { type: 'text', value: m.lookback || '7d' });
  const query = h('input', { type: 'text', value: m.query || '', placeholder: 'words to search your notes for' });
  const instructions = h('textarea', { rows: 10, value: note.body, placeholder: 'Standing instructions: describe your business and what this agent should focus on.' });
  const f = (label, el, help) => h('label', { class: 'field' }, h('span', null, label), el, help ? h('small', null, help) : null);
  const kindFields = h('div');
  const showKind = () => {
    const k = kind.value;
    clear(kindFields,
      k === 'research' ? [f('Sources', sources, 'Blogs, news sites, YouTube channels, subreddits and newsletters all have feeds.'), f('Articles per run', maxItems)] : null,
      k === 'prompt' ? f('Search query', query, 'Which notes to read; empty uses the instructions.') : null,
      k === 'muse' || k === 'prompt' ? f('Look back', lookback, 'How far back recent notes go, e.g. 7d') : null);
    every.closest('.field')?.classList.toggle('hidden', timing.value !== 'every');
    at.closest('.field')?.classList.toggle('hidden', timing.value !== 'at');
  };
  kind.addEventListener('change', showKind);
  timing.addEventListener('change', showKind);

  const save = async (run) => {
    const title = name.value.trim();
    if (!title) return toast('Name the agent');
    const meta = { ...m, kind: kind.value, enabled: enabled.checked };
    delete meta.at; delete meta.every;
    if (timing.value === 'at') meta.at = at.value; else meta.every = every.value.trim() || '6h';
    if (kind.value === 'research') {
      meta.sources = sources.value.split('\n').map((s) => s.trim()).filter(Boolean);
      meta.max_items = Number(maxItems.value) || 3;
    }
    if (kind.value === 'prompt') meta.query = query.value.trim();
    if (kind.value === 'muse' || kind.value === 'prompt') meta.lookback = lookback.value.trim() || '7d';
    const p = note.path || `agents/${title.replace(/[/\\:*?"<>|#^[\]]/g, ' ').trim()}.md`;
    try {
      await put('notes/' + enc(p), { title, tags: note.tags?.length ? note.tags : ['agent'], body: instructions.value, meta });
      if (run) await post('agents/run', { agent: p });
      toast(run ? 'Saved and queued' : 'Saved', 'ok');
      location.hash = '#/agents';
    } catch (e) { errToast(e); }
  };
  clear(box,
    h('div', { class: 'topbar' }, h('button', { class: 'icon-btn', 'aria-label': 'Back', onclick: () => history.back() }, icon('back')),
      h('h1', null, note.path ? note.title : 'New agent'),
      h('button', { class: 'btn small', onclick: () => save(true) }, icon('play', 14), 'Save & run'),
      h('button', { class: 'btn primary small', onclick: () => save(false) }, 'Save')),
    h('div', { class: 'card' },
      h('label', { class: 'switch' }, enabled, 'Enabled (runs on its schedule)'),
      f('Name', name), f('Kind', kind),
      h('div', { class: 'fields2' }, f('Schedule', timing), f('Interval', every), f('Time', at)),
      kindFields,
      f('Instructions', instructions, 'Agents read these every run: tell them about your business, customers and what matters.')));
  showKind();
}

// ---------- Email ----------

export async function emailView(box, _arg, params) {
  const filter = params.get('f') || '';
  const load = async () => {
    const [st, notes] = await Promise.all([get('email'), get('notes?prefix=email/&limit=300')]);
    if (!st.host) {
      return clear(box, topbar('Email'), h('div', { class: 'card' },
        h('p', null, 'Link your email and the server reads new messages, summarizes them, lists what needs a reply and can write reply drafts into your Drafts folder.'),
        h('p', { class: 'muted small' }, 'It never sends mail. Your password is stored only on your server.'),
        h('a', { class: 'btn primary', href: '#/settings?s=email' }, 'Set up email')));
    }
    const shown = filter === 'reply' ? notes.filter((n) => (n.tags || []).includes('needs-reply')) : notes;
    const needs = notes.filter((n) => (n.tags || []).includes('needs-reply')).length;
    clear(box, topbar('Email',
      h('button', { class: 'btn small', onclick: async (e) => {
        e.target.disabled = true;
        try { const r = await post('email/check', {}); toast(r.new ? `${r.new} new message(s)` : 'No new mail'); } catch (x) { errToast(x); }
        e.target.disabled = false;
      } }, icon('refresh', 14), 'Check now')),
    h('div', { class: 'row small muted', style: { marginBottom: '10px' } },
      h('span', { class: 'chip ' + (st.last_error ? 'err' : st.enabled ? 'ok' : '') }, st.enabled ? (st.last_error ? 'error' : 'linked') : 'paused'),
      h('span', null, `${st.username} · checked ${ago(st.last_check)}`), st.last_error ? h('span', { style: { color: 'var(--danger)' } }, st.last_error) : null),
    h('div', { class: 'tabs' }, h('a', { class: 'chip' + (filter ? '' : ' on'), href: '#/email' }, 'All ' + notes.length),
      h('a', { class: 'chip' + (filter === 'reply' ? ' on' : ''), href: '#/email?f=reply' }, 'Needs reply ' + needs)),
    h('div', { class: 'card list' }, shown.length ? shown.map((n) => h('a', { class: 'item', href: noteHref(n.path) },
      h('span', { class: 'bar', style: { background: (n.tags || []).includes('needs-reply') ? 'var(--warning)' : 'var(--line)' } }),
      h('div', { class: 'grow' }, h('div', { class: 'title ellipsis' }, n.title)),
      h('span', { class: 'when' }, when(n.modified)))) : h('div', { class: 'empty' }, 'No email yet. The first check reads the last few days.')));
  };
  await load();
  return { refresh: (t, d) => { if (t === 'email' || (t === 'note' && d?.path?.startsWith('email/'))) load(); } };
}

// ---------- Settings ----------

export async function settingsView(box, _arg, params) {
  const sections = h('div');
  clear(box, topbar('Settings'), sections);
  const jump = params.get('s');
  const parts = [themeSection(), modelsSection(), notifySection(), emailSection(), backupSection(), httpsSection(), connectionSection()];
  for (const p of parts) sections.append(...p.el);
  await Promise.allSettled(parts.map((p) => p.load()));
  if (jump) document.getElementById('s-' + jump)?.scrollIntoView({ behavior: 'smooth' });
}

const card = (id, title, ...content) => {
  const body = h('div', null, h('span', { class: 'spinner' }));
  return { el: [h('div', { class: 'label', id: 's-' + id }, title), h('div', { class: 'card' }, ...content, body)], body };
};

function themeSection() {
  const c = card('theme', 'Theme');
  return { el: c.el, load: async () => {
    const { current, themes } = await get('themes');
    const draw = (cur) => clear(c.body, h('p', { class: 'small muted', style: { marginTop: 0 } }, 'Applies to every device: the web app, the Mac app and the Android app.'),
      h('div', { class: 'themes' }, themes.map((t) => h('button', {
        class: 'theme-card' + (t.id === cur ? ' on' : ''), style: { background: t.colors.panel, color: t.colors.text, borderColor: t.id === cur ? t.colors.primary : t.colors.line },
        onclick: async () => {
          try { await put('settings', { theme: t.id }); applyTheme(t); draw(t.id); } catch (e) { errToast(e); }
        } }, h('b', null, t.name), h('div', { class: 'swatches' },
        ['void', 'primary', 'secondary', 'tertiary', 'success'].map((k) => h('i', { style: { background: t.colors[k] } }))),
      h('div', { style: { fontSize: '11px', color: t.colors.dim } }, t.dark ? 'Dark' : 'Light')))),
      h('p', { class: 'small faint' }, 'Make your own: drop a JSON file in <vault>/.brain/themes/ on the server (see docs/THEMES.md).'));
    draw(current);
  } };
}

function modelsSection() {
  const c = card('models', 'AI models');
  return { el: c.el, load: async () => {
    let m;
    try { m = await get('models'); } catch (e) { return clear(c.body, h('p', { style: { color: 'var(--danger)' } }, e.message)); }
    const can = (x, cap) => (x.capabilities || []).includes(cap);
    const opts = (cap, cur, extra) => [extra, ...m.models.filter((x) => can(x, cap)).map((x) =>
      h('option', { value: x.name, selected: x.name === cur || x.name === cur + ':latest' ? true : undefined }, `${x.name} (${(x.size / 1e9).toFixed(1)} GB)`))];
    const chatSel = h('select', null, opts('completion', m.chat_model));
    const agentSel = h('select', null, opts('completion', m.agent_model, h('option', { value: '', selected: !m.agent_model ? true : undefined }, 'Same as chat')));
    const visionSel = h('select', null, opts('vision', m.vision_model, h('option', { value: '', selected: !m.vision_model ? true : undefined }, 'Automatic')));
    const saveBtn = h('button', { class: 'btn primary small', onclick: async () => {
      saveBtn.disabled = true;
      try { await put('models', { chat_model: chatSel.value, agent_model: agentSel.value, vision_model: visionSel.value }); toast('Models switched', 'ok'); } catch (e) { errToast(e); }
      saveBtn.disabled = false;
    } }, 'Save');
    clear(c.body,
      h('label', { class: 'field' }, h('span', null, 'Chat'), chatSel, h('small', null, 'Answers your questions. Use the best model your server can run.')),
      h('label', { class: 'field' }, h('span', null, 'Background work'), agentSel,
        h('small', null, 'Agents, inbox sorting, web clips and email summaries. A small model (e.g. qwen3:1.7b or llama3.2:3b) makes them several times faster on a CPU.')),
      h('label', { class: 'field' }, h('span', null, 'Vision'), visionSel, h('small', null, 'Describes photos. Automatic uses the chat model if it can see.')),
      h('div', { class: 'row' }, h('span', { class: 'small faint grow' }, 'Embeddings: ' + m.embed_model + ' · install more with: ollama pull <name>'), saveBtn));
  } };
}

function notifySection() {
  const c = card('notify', 'Notifications');
  return { el: c.el, load: async () => {
    const [info, settings] = await Promise.all([get('push').catch((e) => ({ error: e.message })), get('settings')]);
    const ok = window.isSecureContext && 'serviceWorker' in navigator && 'PushManager' in window;
    const reg = ok ? await navigator.serviceWorker.ready.catch(() => null) : null;
    const sub = reg ? await reg.pushManager.getSubscription() : null;
    const ntfy = h('input', { type: 'url', value: settings.notify_url || '', placeholder: 'https://ntfy.sh/your-secret-topic' });
    const enable = async () => {
      try {
        if ((await Notification.requestPermission()) !== 'granted') return toast('Notifications are blocked for this site', 'err');
        const key = Uint8Array.from(atob(info.public_key.replace(/-/g, '+').replace(/_/g, '/')), (ch) => ch.charCodeAt(0));
        const s = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
        await post('push/subscribe', s.toJSON());
        toast('Notifications on for this device', 'ok');
        setTimeout(() => location.reload(), 800);
      } catch (e) { errToast(e); }
    };
    clear(c.body,
      h('p', { class: 'small muted', style: { marginTop: 0 } }, 'Get a notification when an agent finishes, your briefing is ready or something fails.'),
      !ok ? h('p', { class: 'small', style: { color: 'var(--warning)' } }, 'This page isn’t on HTTPS, so the browser won’t allow notifications here. See HTTPS below.')
        : sub ? h('div', { class: 'row' }, h('span', { class: 'chip ok' }, 'On for this device'),
          h('button', { class: 'btn small', onclick: () => post('push/test', {}).then(() => toast('Sent')) }, 'Send a test'),
          h('button', { class: 'btn ghost small', onclick: async () => { await post('push/unsubscribe', { endpoint: sub.endpoint }); await sub.unsubscribe(); location.reload(); } }, 'Turn off'))
          : h('button', { class: 'btn primary small', onclick: enable, disabled: !info.public_key }, icon('bell', 14), 'Turn on for this device'),
      info.devices?.length ? h('div', { class: 'small muted', style: { marginTop: '10px' } }, 'Devices: ' + info.devices.map((d) => d.device || d.service).join(', ')) : null,
      h('label', { class: 'field', style: { marginTop: '14px' } }, h('span', null, 'Also send to ntfy (optional)'), ntfy,
        h('small', null, 'For devices that can’t use web notifications. Pick a long, secret topic name.')),
      h('button', { class: 'btn small', onclick: async () => {
        try { await put('settings', { notify_url: ntfy.value.trim() }); toast('Saved', 'ok'); } catch (e) { errToast(e); }
      } }, 'Save'));
  } };
}

function emailSection() {
  const c = card('email', 'Email');
  return { el: c.el, load: async () => {
    const st = await get('email');
    const v = (k, d = '') => (st[k] ?? d);
    const field = (label, el, help) => h('label', { class: 'field' }, h('span', null, label), el, help ? h('small', null, help) : null);
    const enabled = h('input', { type: 'checkbox', checked: st.enabled });
    const host = h('input', { type: 'text', value: v('host'), placeholder: 'mail.spacemail.com' });
    const port = h('input', { type: 'number', value: v('port', 993) });
    const security = h('select', null, h('option', { value: 'tls' }, 'SSL/TLS (port 993)'), h('option', { value: 'starttls' }, 'STARTTLS (port 143)'));
    security.value = v('security', 'tls');
    const username = h('input', { type: 'email', value: v('username'), placeholder: 'you@yourbusiness.com', autocomplete: 'off' });
    const password = h('input', { type: 'password', placeholder: st.has_password ? '•••••••• (saved; type to change)' : 'Password or app password', autocomplete: 'new-password' });
    const name = h('input', { type: 'text', value: v('name'), placeholder: 'Your name, for drafts' });
    const folder = h('input', { type: 'text', value: v('folder', 'INBOX') });
    const drafts = h('input', { type: 'text', value: v('drafts'), placeholder: 'Found automatically' });
    const poll = h('input', { type: 'number', min: 2, value: v('poll_minutes', 10) });
    const days = h('input', { type: 'number', min: 1, max: 90, value: v('days', 7) });
    const summarize = h('input', { type: 'checkbox', checked: st.summarize ?? true });
    const skip = h('textarea', { rows: 2, value: (st.skip || []).join('\n'), placeholder: 'noreply@\nnewsletter' });
    const signature = h('textarea', { rows: 3, value: v('signature'), placeholder: 'Best,\nYour Name\nYour Business' });
    const out = h('div', { class: 'small', style: { minHeight: '20px', margin: '8px 0' } });
    const body = () => ({
      enabled: enabled.checked, host: host.value.trim(), port: Number(port.value) || 993, security: security.value,
      username: username.value.trim(), password: password.value || undefined, name: name.value.trim(), folder: folder.value.trim(),
      drafts: drafts.value.trim(), poll_minutes: Number(poll.value) || 10, days: Number(days.value) || 7, summarize: summarize.checked,
      skip: skip.value.split('\n').map((s) => s.trim()).filter(Boolean), signature: signature.value,
    });
    security.addEventListener('change', () => { port.value = security.value === 'tls' ? 993 : 143; });
    clear(c.body,
      h('p', { class: 'small muted', style: { marginTop: 0 } }, 'The server reads this mailbox read-only (nothing is marked as read), saves each message as a note in email/ with a summary, and can save AI reply drafts in your Drafts folder. It never sends mail. The password stays on the server, in a file only it can read.'),
      h('label', { class: 'switch' }, enabled, 'Check this mailbox'),
      h('div', { class: 'fields2' }, field('IMAP server', host), field('Security', security), field('Port', port)),
      h('div', { class: 'fields2' }, field('Username', username), field('Password', password)),
      h('div', { class: 'fields2' }, field('Your name', name), field('Mailbox', folder), field('Drafts folder', drafts)),
      h('div', { class: 'fields2' }, field('Check every (minutes)', poll), field('First import: days back', days)),
      h('label', { class: 'switch' }, summarize, 'Summarize each email and flag the ones that need a reply'),
      field('Skip senders containing', skip, 'One per line. Saves AI time on newsletters and robots.'),
      field('Signature for drafts', signature),
      out,
      h('div', { class: 'row' },
        h('button', { class: 'btn small', onclick: async () => {
          out.textContent = 'Connecting…'; out.style.color = '';
          try { const r = await post('email/test', body()); out.textContent = `✓ Connected: ${r.messages} message(s) in ${folder.value || 'INBOX'}`; out.style.color = 'var(--success)'; }
          catch (e) { out.textContent = e.message; out.style.color = 'var(--danger)'; }
        } }, 'Test connection'),
        h('span', { class: 'grow' }),
        h('button', { class: 'btn primary small', onclick: async () => {
          try { await put('email', body()); password.value = ''; toast('Email settings saved', 'ok'); } catch (e) { errToast(e); }
        } }, 'Save')),
      h('p', { class: 'small faint' }, 'Spacemail: mail.spacemail.com, SSL/TLS, port 993, your full address as username. Gmail and Outlook need an app password.'));
  } };
}

function backupSection() {
  const c = card('backup', 'Backups');
  return { el: c.el, load: async () => {
    const [b, s] = await Promise.all([get('backup'), get('settings')]);
    const on = h('input', { type: 'checkbox', checked: !s.backup_off });
    const hour = h('select', null, Array.from({ length: 24 }, (_, i) => h('option', { value: i, selected: i === s.backup_hour ? true : undefined }, String(i).padStart(2, '0') + ':00')));
    const save = () => put('settings', { backup_off: !on.checked, backup_hour: Number(hour.value) }).then(() => toast('Saved', 'ok')).catch(errToast);
    on.addEventListener('change', save);
    hour.addEventListener('change', save);
    clear(c.body,
      h('p', { class: 'small muted', style: { marginTop: 0 } }, 'Every night the server saves a snapshot of all notes (a git commit in the vault). Any note can be restored from its History.'),
      b.error ? h('p', { class: 'small', style: { color: 'var(--danger)' } }, b.error) : null,
      h('div', { class: 'row' }, h('label', { class: 'switch', style: { margin: 0 } }, on, 'Nightly snapshot at'), hour, h('span', { class: 'grow' }),
        h('button', { class: 'btn small', onclick: async (e) => {
          e.target.disabled = true;
          try { const r = await post('backup', {}); toast(r.changed ? 'Snapshot saved' : 'Nothing changed since the last snapshot', 'ok'); } catch (x) { errToast(x); }
          e.target.disabled = false;
        } }, 'Snapshot now')),
      h('div', { class: 'small muted', style: { marginTop: '10px' } }, b.last ? `Last snapshot ${ago(b.last.at)} · ${b.recent.length >= 10 ? '10+' : b.recent.length} recent` : 'No snapshots yet'),
      h('div', { class: 'small muted' }, b.remote ? 'Off-site copy: ' + b.remote : 'Off-site copy: none. Add a git remote named origin in the vault on the server to push each snapshot (see README).'));
  } };
}

function httpsSection() {
  const c = card('https', 'HTTPS');
  return { el: c.el, load: async () => {
    const secure = location.protocol === 'https:';
    const ca = await fetch('/ca.crt', { method: 'HEAD' }).then((r) => r.ok && (r.headers.get('Content-Type') || '').includes('x509')).catch(() => false);
    clear(c.body,
      secure ? h('p', { class: 'small' }, h('span', { class: 'chip ok' }, 'Secure'), ' This page is on HTTPS: notifications, voice memos and installing the app all work.')
        : h('p', { class: 'small' }, h('span', { class: 'chip warn' }, 'Not secure'), ' Browsers only allow notifications, the microphone and app install on HTTPS pages.'),
      ca ? h('div', { class: 'small muted' },
        h('p', null, 'This server has its own certificate authority. Install it once on each device:'),
        h('ol', null,
          h('li', null, h('a', { href: '/ca.crt', download: 'second-brain-ca.crt' }, 'Download the certificate')),
          h('li', null, 'Android: Settings → Security → Encryption & credentials → Install a certificate → CA certificate.'),
          h('li', null, 'Mac: open the file, then in Keychain Access set it to “Always Trust”. iPhone: install the profile, then Settings → General → About → Certificate Trust Settings.'),
          h('li', null, 'Open ', h('b', null, `https://${location.hostname}:7443`)))) :
        h('p', { class: 'small muted' }, 'Turn on HTTPS on the server: sudo ./install.sh --with-https (see README → HTTPS).'));
  } };
}

// pairDevice shows a one-time 6-digit code another device can sign in with.
async function pairDevice() {
  try {
    const { code, expires_in } = await post('pair/start', {});
    const left = h('p', { class: 'small muted center' });
    const until = Date.now() + expires_in * 1000;
    const tick = () => {
      const s = Math.max(0, Math.round((until - Date.now()) / 1000));
      left.textContent = s ? `Works once · ${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')} left` : 'Expired: make a new one';
      if (s && document.body.contains(left)) setTimeout(tick, 1000);
    };
    sheet('Pair a device',
      h('p', { class: 'muted' }, 'On the other device, open Second Brain (app or this web address) and enter:'),
      h('p', { class: 'mono center', style: { fontSize: '15px' } }, location.origin),
      h('p', { class: 'mono center', style: { fontSize: '44px', fontWeight: 800, letterSpacing: '4px', margin: '8px 0' } }, code.slice(0, 3) + ' ' + code.slice(3)),
      left);
    tick();
  } catch (e) { errToast(e); }
}

function connectionSection() {
  const c = card('connection', 'This device');
  let installEvent = null;
  window.addEventListener('beforeinstallprompt', (e) => { e.preventDefault(); installEvent = e; });
  return { el: c.el, load: async () => {
    const t = getToken();
    const st = await get('status');
    clear(c.body,
      h('div', { class: 'small muted' }, `Server ${st.version} · ${app.live ? 'live updates on' : 'live updates reconnecting'}`),
      h('div', { class: 'small muted mono', style: { margin: '6px 0 12px' } }, `Token: ${t.length} characters · ${t.slice(0, 4)}…${t.slice(-4)} · check ${await tokenCheck(t)}`),
      h('div', { class: 'row' },
        h('button', { class: 'btn small', onclick: () => {
          if (installEvent) installEvent.prompt();
          else sheet('Install the app', h('p', null, 'Android (Chrome): menu ⋮ → Install app / Add to Home screen.'),
            h('p', null, 'iPhone (Safari): Share → Add to Home Screen.'), h('p', null, 'Mac/PC (Chrome or Edge): the install icon in the address bar.'),
            h('p', { class: 'small muted' }, 'Notifications and the share sheet need HTTPS.'));
        } }, 'Install as an app'),
        h('button', { class: 'btn small', onclick: pairDevice }, 'Pair a device'),
        h('button', { class: 'btn ghost small', onclick: () => { setToken(''); location.reload(); } }, icon('logout', 14), 'Sign out')));
  } };
}
