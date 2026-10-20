# Brain HTTP API (v0.3)

Base URL: `http://<host>:7777/api` (or `https://<host>:7443/api` with HTTPS).
When the server has `BRAIN_TOKEN` set, send `Authorization: Bearer <token>`.
EventSource clients may use `?token=` instead. `/api/health` is always open;
so are the web app's files outside `/api/`. Errors are `{"error": "message"}`
with a 4xx/5xx status.

Note paths are vault-relative and end in `.md`, e.g. `feed/2026-10-17 Title.md`.
URL-encode each path segment.

## Notes, search, chat

| Method & path | Body / query | Returns |
|---|---|---|
| `GET /health` | | `{status, version}` |
| `GET /status` | | vault path, AI status, embedding counts |
| `GET /dashboard` | | `{stats, ai, feed, ideas, reports, inbox, recent, tasks, runs, greeting}` |
| `GET /notes` | `?prefix=feed/&limit=` | `[{path, title, tags, modified}]` newest first |
| `GET /notes/{path}` | | `{note: {path, title, tags, body, links, modified, meta}, backlinks: [...]}` |
| `PUT /notes/{path}` | `{title, tags, body, meta}` | the saved note (creates or replaces) |
| `DELETE /notes/{path}` | | 204 |
| `GET /search` | `?q=&limit=` | `[{path, title, snippet, score}]` (keyword + semantic) |
| `GET /resolve` | `?name=` | `{path}` for a `[[wikilink]]` name |
| `POST /capture` | `{text?, source?, attachments?: [{name, type, data}]}` | new note (201) in `inbox/`, or in `clips/` when `text` is only a URL |
| `POST /clip` | `{url, source?}` | new clip note (201); text and summary follow in the background |
| `POST /chat` | `{messages: [{role, content, images?}], save?}` | NDJSON: `{delta}`… then `{done, answer, sources, saved?}` or `{error}` |
| `GET /files/{path}` | | an attachment's bytes |
| `GET /graph` | | `{nodes, edges}` |
| `POST /tasks/complete` | `{path, text}` | 204; ticks the matching `- [ ]` |
| `POST /sync` | | 204; rescan the vault now |
| `GET /events` | | Server-Sent Events: `note`, `run`, `sync`, `settings`, `email`, `backup` |

## Inbox triage

| Method & path | Body | Returns |
|---|---|---|
| `GET /inbox` | `?limit=` | `{items: [{path, title, preview, modified, suggestion?: {folder, tags, title}, pending}], folders: [...]}` |
| `POST /inbox/file` | `{path, folder, tags, title}` | the moved note; 400 for reserved folders or non-inbox notes |
| `POST /inbox/suggest` | `{path?}` | 202 `{queued}`; empty path = every inbox note without a suggestion |

Suggestions are made in the background after each capture (after its
attachments are read) and stored in the note's frontmatter as `suggested`.

## Agents

| Method & path | Body / query | Returns |
|---|---|---|
| `GET /agents` | | agent specs + `last_run`, `next_run`, `running`, `queued`, `error` |
| `POST /agents/run` | `{agent}` (name or path) | 202 |
| `GET /runs` | `?agent=&limit=` | `[{id, agent, started, finished, status, message, outputs}]` |

Agent kinds: `research`, `muse`, `prompt`, `briefing`. `at: "HH:MM"` in the
frontmatter runs an agent daily at that local time.

## Settings, models, themes

| Method & path | Body | Returns |
|---|---|---|
| `GET /settings` | | `{chat_model, vision_model, agent_model, theme, backup_off, backup_hour, notify_url}` |
| `PUT /settings` | any subset of the above | the new settings; 400 for unknown models/themes, bad hour or URL |
| `GET /models` | | `{chat_model, agent_model, vision_model, vision_active, embed_model, models: [{name, size, family, parameter_size, capabilities}]}` |
| `PUT /models` | `{chat_model?, vision_model?, agent_model?}` | as `GET /models` |
| `GET /themes` | | `{current, themes: [{id, name, dark, glow, shape, colors: {void, base, panel, raised, line, primary, secondary, tertiary, success, warning, danger, info, text, dim, faint}}]}` |

`agent_model: ""` means background work uses the chat model. Custom themes:
see [THEMES.md](THEMES.md).

## Backups and history

| Method & path | Body / query | Returns |
|---|---|---|
| `GET /backup` | | `{enabled, hour, error?, remote?, last?, recent: [{commit, at, message}]}` |
| `POST /backup` | | `{snapshot, changed}`; commits the vault now |
| `GET /history/{path}` | | snapshots in which the note changed, newest first |
| `GET /version` | `?path=&commit=` | the note as it was in that snapshot |
| `POST /restore` | `{path, commit}` | the restored note (the current version is backed up first) |

## Email

| Method & path | Body | Returns |
|---|---|---|
| `GET /email` | | settings (no password) + `has_password, last_check, last_error, imported` |
| `PUT /email` | `{enabled, host, port, security: tls\|starttls, username, password?, address, name, folder, drafts, poll_minutes, days, summarize, skip, signature}` | as `GET`; an empty/missing password keeps the saved one |
| `POST /email/test` | same as `PUT` | `{ok, messages}` or 502 with the reason |
| `POST /email/check` | | `{new}`; import now |
| `POST /email/draft` | `{path, instructions?}` | `{draft, mailbox}`; the draft is saved in the mailbox's Drafts folder. Never sends. |

Imported messages are notes in `email/` with `from`, `from_addr`, `to`,
`date`, `message_id` in their frontmatter; with `summarize`, a background job
adds Summary / Action items / Needs reply and the `needs-reply` tag.

## Notifications

| Method & path | Body | Returns |
|---|---|---|
| `GET /push` | | `{public_key, devices}`; the VAPID key for `PushManager.subscribe` |
| `POST /push/subscribe` | a `PushSubscription` JSON (`{endpoint, keys: {p256dh, auth}}`) | 204 |
| `POST /push/unsubscribe` | `{endpoint}` | 204 |
| `POST /push/test` | | 202; sends a test notification to every device |

Push payloads are JSON `{title, body, path?}`.

## Attachments

`data` is base64; `type` is a MIME type (inferred from `name` if empty).
Accepted: JPEG, PNG, WebP, GIF, HEIC images; M4A, MP3, WAV, OGG/Opus, WebM,
FLAC, AAC, AMR, 3GP audio; PDF. At most 8 per request, 25 MB each. They're
stored in `attachments/` and embedded as `![[path]]`. A background worker
replaces each `_⏳ …_` placeholder with an **Image description**, a
**Transcript** or a PDF **Summary**, emitting a `note` event.

Times are Unix seconds, except `note.modified` (RFC 3339).
