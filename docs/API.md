# Brain HTTP API (v0.2)

Base URL: `http://<host>:7777/api`. When the server has `BRAIN_TOKEN` set, send
`Authorization: Bearer <token>`. EventSource clients may use `?token=` instead.
`/api/health` is always open. Errors are `{"error": "message"}` with a 4xx/5xx status.

Note paths are vault-relative and end in `.md`, e.g. `feed/2026-10-17 Title.md`.
URL-encode each path segment.

| Method & path | Body / query | Returns |
|---|---|---|
| `GET /health` | | `{status, version}` |
| `GET /status` | | vault path, AI status, embedding counts |
| `GET /dashboard` | | `{stats, ai, feed, ideas, reports, inbox, recent, tasks, runs, greeting}` |
| `GET /notes` | `?prefix=feed/&limit=` | `[{path, title, tags, modified}]` newest first |
| `GET /notes/{path}` | | `{note: {path, title, tags, body, links, modified, meta}, backlinks: [...]}` |
| `PUT /notes/{path}` | `{title, tags, body, meta}` | the saved note (creates or replaces) |
| `DELETE /notes/{path}` | | 204 |
| `GET /search` | `?q=&limit=` | `[{path, title, snippet, score}]` (hybrid keyword + semantic) |
| `GET /resolve` | `?name=` | `{path}` for a `[[wikilink]]` name |
| `POST /capture` | `{text?, source?, attachments?: [{name, type, data}]}` | new note in `inbox/` (201); see *Attachments* |
| `POST /chat` | `{messages: [{role, content, images?}], save?}` | NDJSON stream: `{delta}`… then `{done, answer, sources, saved?}` or `{error}` |
| `GET /models` | | `{chat_model, vision_model, vision_active, embed_model, models: [{name, size, family, parameter_size, capabilities}]}` |
| `PUT /models` | `{chat_model?, vision_model?}` | switches live and saves to `.brain/settings.json`; returns `GET /models`. 400 if a model isn't installed or can't do the job |
| `GET /files/{path}` | | an attachment's bytes (images and audio only) |
| `GET /graph` | | `{nodes: [{id, title, group, links}], edges: [{source, target}]}` |
| `POST /tasks/complete` | `{path, text}` | 204; ticks the matching `- [ ]` |
| `GET /agents` | | agent specs + `last_run`, `next_run`, `running`, `error` |
| `POST /agents/run` | `{agent}` (name or path) | 202 |
| `GET /runs` | `?agent=&limit=` | `[{id, agent, started, finished, status, message, outputs}]` |
| `POST /sync` | | 204; rescan the vault now |
| `GET /events` | | Server-Sent Events: `note`, `run`, `sync` |

Times are Unix seconds, except `note.modified`, which is RFC 3339.

## Models

`capabilities` comes from Ollama: `completion` (can chat), `vision` (reads
images), `embedding`, `tools`, `thinking`. `vision_model: ""` means automatic:
the chat model sees images if it has `vision`, otherwise `vision_active` is
`""` and image requests fail with a message saying how to fix it. The
embedding model is only set by `BRAIN_EMBED_MODEL`; changing it re-embeds every
note once, and search only compares vectors from the current model.

`GET /dashboard` → `ai` also reports `vision_model` (the active one), `audio`
(transcription works) and `audio_error` (why not).

## Attachments

`data` is base64; `type` is a MIME type (inferred from `name` if empty).
Accepted: JPEG, PNG, WebP, GIF, HEIC images and M4A, MP3, WAV, OGG/Opus,
WebM, FLAC, AAC, AMR, 3GP audio, at most 8 per request and 25 MB each.
They're stored in `attachments/` and embedded in the note as `![[path]]`.

The note is returned at once. A background worker then replaces each
`_⏳ Describing …_` / `_⏳ Transcribing …_` placeholder with an
**Image description** (vision model: summary, details, and any readable text)
or a **Transcript** (whisper.cpp), saving the note again, which emits a `note`
event. A voice memo with no typed text is retitled from its first sentence.
Failures replace the placeholder with a `⚠️` line saying why.

Chat `images` are base64 strings on a user message, as in Ollama's API; a turn
with images is answered by the vision model. With `save: true` the images are
stored in `attachments/` and embedded in the saved chat note.
