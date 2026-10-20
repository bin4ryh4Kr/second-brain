// A small Markdown renderer for notes: headings, lists, task boxes,
// quotes, code, tables, links, [[wikilinks]] and ![[embeds]]. Every piece
// of note text is HTML-escaped before tags are added, and only http(s)
// and mailto links are kept, so a note can't run script in the app.

const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');

function safeURL(u) {
  const t = u.trim();
  return /^(https?:|mailto:)/i.test(t) ? t : null;
}

// inline renders one line. Code spans are cut out first so their content
// isn't formatted.
function inline(src) {
  const codes = [];
  let s = src.replace(/`([^`]+)`/g, (_, c) => { codes.push(c); return `\u0000${codes.length - 1}\u0000`; });
  s = esc(s);
  // ![[embed]] is handled at block level; inline ones become links.
  s = s.replace(/!\[\[([^\]]+)\]\]/g, (_, t) => `<a class="wiki" data-wiki="${t}">${t}</a>`);
  s = s.replace(/\[\[([^\]|]+)(?:\|([^\]]+))?\]\]/g, (_, t, label) => `<a class="wiki" data-wiki="${t}">${label || t}</a>`);
  s = s.replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, (m, alt, u) => {
    const url = safeURL(u.replace(/&amp;/g, '&'));
    return url ? `<a href="${esc(url)}" target="_blank" rel="noopener noreferrer">🖼 ${alt || 'image'}</a>` : m;
  });
  s = s.replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (m, label, u) => {
    const url = safeURL(u.replace(/&amp;/g, '&'));
    return url ? `<a href="${esc(url)}" target="_blank" rel="noopener noreferrer">${label}</a>` : m;
  });
  s = s.replace(/&lt;(https?:\/\/[^\s&]+)&gt;/g, (_, u) => `<a href="${u}" target="_blank" rel="noopener noreferrer">${u}</a>`);
  s = s.replace(/(^|[\s(])(https?:\/\/[^\s<)]+)/g, (_, pre, u) => `${pre}<a href="${u}" target="_blank" rel="noopener noreferrer">${u}</a>`);
  s = s.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>').replace(/__([^_]+)__/g, '<strong>$1</strong>');
  s = s.replace(/(^|[^*\w])\*([^*\s][^*]*)\*/g, '$1<em>$2</em>');
  s = s.replace(/(^|[^_\w])_([^_\s][^_]*)_(?=[^_\w]|$)/g, (m, pre, t) =>
    t.startsWith('⏳') ? `${pre}<em class="pending">${t}</em>` : `${pre}<em>${t}</em>`);
  s = s.replace(/~~([^~]+)~~/g, '<del>$1</del>');
  return s.replace(/\u0000(\d+)\u0000/g, (_, i) => `<code>${esc(codes[+i])}</code>`);
}

// render returns HTML. Task checkboxes carry their text in data-task so a
// click can tick the right one through /api/tasks/complete.
export function render(md) {
  const lines = String(md || '').replace(/\r\n/g, '\n').split('\n');
  const out = [];
  let i = 0;
  let list = null; // 'ul' | 'ol'
  const closeList = () => { if (list) { out.push(`</${list}>`); list = null; } };

  while (i < lines.length) {
    const line = lines[i];
    const t = line.trim();

    if (t.startsWith('```')) {
      closeList();
      const code = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) code.push(lines[i++]);
      i++;
      out.push(`<pre><code>${esc(code.join('\n'))}</code></pre>`);
      continue;
    }
    const embed = t.match(/^!\[\[([^\]]+)\]\]$/);
    if (embed) {
      closeList();
      out.push(`<div class="embed" data-embed="${esc(embed[1])}"></div>`);
      i++;
      continue;
    }
    if (!t) { closeList(); i++; continue; }
    const hd = t.match(/^(#{1,6})\s+(.*)$/);
    if (hd) {
      closeList();
      const n = Math.min(hd[1].length, 4);
      out.push(`<h${n}>${inline(hd[2])}</h${n}>`);
      i++;
      continue;
    }
    if (/^(-{3,}|\*{3,}|_{3,})$/.test(t)) { closeList(); out.push('<hr>'); i++; continue; }
    if (t.startsWith('>')) {
      closeList();
      const q = [];
      while (i < lines.length && lines[i].trim().startsWith('>')) q.push(lines[i++].trim().replace(/^>\s?/, ''));
      out.push(`<blockquote>${render(q.join('\n'))}</blockquote>`);
      continue;
    }
    if (t.startsWith('|') && i + 1 < lines.length && /^\|?[\s:-]+\|[\s|:-]*$/.test(lines[i + 1].trim())) {
      closeList();
      const row = (l) => l.trim().replace(/^\||\|$/g, '').split('|').map((c) => c.trim());
      const head = row(lines[i]);
      i += 2;
      const rows = [];
      while (i < lines.length && lines[i].trim().startsWith('|')) rows.push(row(lines[i++]));
      out.push('<table><thead><tr>' + head.map((c) => `<th>${inline(c)}</th>`).join('') + '</tr></thead><tbody>' +
        rows.map((r) => '<tr>' + r.map((c) => `<td>${inline(c)}</td>`).join('') + '</tr>').join('') + '</tbody></table>');
      continue;
    }
    const task = t.match(/^[-*+]\s+\[( |x|X)\]\s+(.*)$/);
    const ul = t.match(/^[-*+]\s+(.*)$/);
    const ol = t.match(/^\d+[.)]\s+(.*)$/);
    if (task || ul || ol) {
      const kind = ol && !task && !ul ? 'ol' : 'ul';
      if (list !== kind) { closeList(); out.push(`<${kind}>`); list = kind; }
      if (task) {
        const done = task[1] !== ' ';
        out.push(`<li class="task${done ? ' done' : ''}"><input type="checkbox" ${done ? 'checked disabled' : ''} data-task="${esc(task[2])}"><span>${inline(task[2])}</span></li>`);
      } else {
        out.push(`<li>${inline((ul || ol)[1])}</li>`);
      }
      i++;
      continue;
    }
    closeList();
    const para = [];
    while (i < lines.length) {
      const l = lines[i].trim();
      if (!l || /^(#{1,6}\s|```|>|[-*+]\s|\d+[.)]\s|!\[\[|\|)/.test(l) || /^(-{3,}|\*{3,})$/.test(l)) break;
      para.push(inline(l) + (lines[i].endsWith('  ') ? '<br>' : ''));
      i++;
    }
    out.push(`<p>${para.join(' ')}</p>`);
  }
  closeList();
  return out.join('\n');
}

// strip turns Markdown into one plain line for previews.
export function strip(md, n = 160) {
  const s = String(md || '').replace(/^---[\s\S]*?---/, '').replace(/!\[\[[^\]]+\]\]/g, '').replace(/\[\[([^\]|]+)(\|[^\]]+)?\]\]/g, '$1')
    .replace(/[#*_>`~-]+/g, ' ').replace(/\s+/g, ' ').trim();
  return s.length > n ? s.slice(0, n) + '…' : s;
}
