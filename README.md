# Second Brain

A self-hosted, AI-powered second brain. Everything (your notes, search, AI
chat, research agents, email triage, backups) lives on **one server you own**,
and AI runs there too, through [Ollama](https://ollama.com). Your phone and
laptop are only windows onto it: open the built-in **web app** in any browser,
or use the optional native Mac and Android apps. No cloud services, no
telemetry, and your notes stay plain Markdown files. Free and open source
(MIT).

```
        ┌──────────────────── your server (Ubuntu) ─────────────────────┐
        │  brain serve                                                  │
        │   ├─ vault: Markdown notes + attachments (Obsidian-compatible)│
        │   ├─ search: keyword + semantic       ├─ agents on schedules  │
        │   ├─ AI: Ollama (chat, vision, embeddings) + whisper.cpp      │
        │   ├─ email: IMAP read + AI drafts     ├─ nightly git backups  │
        │   └─ web app + HTTP API (+ HTTPS)     └─ push notifications   │
        └───────────▲──────────────────▲──────────────────▲─────────────┘
                    │      Tailscale / NetBird / LAN      │
         any browser (web app,     Mac app (SwiftUI)   Android app (Compose)
         installable to the        optional            optional
         home screen)
```

## Contents

- [Features](#features)
- [Quick start](#quick-start)
- [Install: server](#install-server)
- [Use it: web app](#use-it-web-app)
- [Optional: Mac and Android apps](#optional-mac-and-android-apps)
- [Daily briefing, inbox sorting and web clips](#daily-briefing-inbox-sorting-and-web-clips)
- [Email](#email)
- [Agents](#agents)
- [Models, vision and audio](#models-vision-and-audio)
- [Making background work fast](#making-background-work-fast)
- [Notifications](#notifications)
- [HTTPS](#https)
- [Themes](#themes)
- [Backups and history](#backups-and-history)
- [Configuration reference](#configuration-reference)
- [CLI and terminal app](#cli-and-terminal-app)
- [Upgrading](#upgrading)
- [Uninstalling](#uninstalling)
- [Security](#security)
- [Troubleshooting](#troubleshooting)
- [Building from source](#building-from-source)
- [Repository layout](#repository-layout)
- [Contributing](#contributing)
- [License](#license)

## Features

| Area | |
|---|---|
| **Vault**: plain Markdown + `[[wikilinks]]`, Obsidian-compatible | Notes, tasks (`- [ ]`), backlinks, graph |
| **Search**: keyword (SQLite FTS5) + semantic (embeddings), blended | Finds a photo of a receipt by what's on it |
| **Ask**: chat with your notes, with cited sources; ask about photos | Streaming answers |
| **Daily briefing**: a "Today" note every morning | New research, email needing replies, inbox, tasks |
| **Inbox sorting**: the AI suggests a folder and tags for each capture | One tap to file |
| **Web clips and PDFs**: share a link or PDF, get a summary + full text | Searchable later |
| **Email**: read a mailbox, summarize each message, flag what needs a reply, write reply drafts into Drafts | Never sends mail |
| **Agents** on schedules: research (RSS), ideas, prompt reports, briefing | Notes as config |
| **Vision**: photos get a description and their text | qwen3-vl, gemma3 … |
| **Voice memos**: recorded on any device, transcribed on the server | whisper.cpp |
| **Live sync**: a change on one device shows on the others at once | Server-Sent Events |
| **Notifications** when agents finish or the briefing is ready | Web Push, ntfy, Android |
| **Backups**: nightly git snapshot of the vault; restore any note version | Optional off-site push |
| **Themes**: 11 built in (dark and light), plus your own | One choice styles every app |
| **HTTPS** for mesh VPNs with a private certificate authority | `install.sh --with-https` |
| **Web app** served by the server; installable to a phone's home screen | Nothing to install |
| Native **Mac** app (menu bar capture, graph) and **Android** app (widget, quick tile, share sheet) | Optional |

## Quick start

On an Ubuntu machine (a spare laptop or mini PC is plenty):

```bash
tar xzf brain-ubuntu-0.3.0.tar.gz && cd brain-ubuntu
sudo ./install.sh --with-ollama --with-vision --with-whisper --with-https --agent-model=qwen3:1.7b
```

Then open `http://<server-ip>:7777` in a browser, paste the token printed at
the end, and you're in.

## Install: server

**Requirements:** Ubuntu 22.04 or newer, x86_64 or arm64, `sudo`, 8 GB RAM
minimum (16 GB recommended), about 10 GB of disk for the models. No GPU
needed.

### 1. Get the package onto the server

Download `brain-ubuntu-<version>.tar.gz` from the
[latest release](../../releases), or build it (`cd server && make package`).

```bash
# On the server, with the GitHub CLI:
gh release download --repo <owner>/second-brain --pattern 'brain-ubuntu-*.tar.gz' --pattern SHA256SUMS.txt
sha256sum --ignore-missing -c SHA256SUMS.txt

# Or copy it from another computer:
scp brain-ubuntu-0.3.0.tar.gz you@server:
# If every SSH connection asks for an SSO login (e.g. NetBird SSH), use one stream:
ssh you@server 'cat > brain-ubuntu-0.3.0.tar.gz' < brain-ubuntu-0.3.0.tar.gz
```

### 2. Run the installer

```bash
tar xzf brain-ubuntu-0.3.0.tar.gz
cd brain-ubuntu
sudo ./install.sh --with-ollama --with-vision --with-whisper --with-https
```

| Flag | What it does |
|---|---|
| `--with-ollama` | Installs Ollama, tunes it for CPU inference and pulls `qwen3:4b-instruct` + `nomic-embed-text` (~2.8 GB). Skip it if Ollama runs on another machine (`OLLAMA_URL`). |
| `--with-vision` | Pulls `qwen3-vl:4b` (~3.3 GB) so photos get described. |
| `--with-whisper` | Builds whisper.cpp 1.9.5 and downloads a speech model (SHA-256 checked) so voice memos get transcribed. |
| `--whisper-model=M` | `tiny`, `base` (default), `small` or `medium`. |
| `--agent-model=M` | Also pulls a small model for background work, e.g. `qwen3:1.7b`. Pick it in Settings → AI models → *Background work*. |
| `--with-https` | Makes a private certificate authority and a certificate for this server's names and IPs (including NetBird/Tailscale), and serves HTTPS on port 7443 as well. See [HTTPS](#https). |
| `--https-names=a,b` | Names/IPs for the certificate, instead of the detected ones. |
| `--laptop` | Keeps serving with the lid closed and masks suspend. Applies after a reboot. |

The installer always installs `git` (backups) and `poppler-utils` (PDFs). It
is idempotent: re-running it upgrades the binary and keeps your settings,
token and notes.

### 3. What gets installed

| Path | Purpose |
|---|---|
| `/usr/local/bin/brain` | Server, web app, terminal app and CLI: one static binary |
| `/etc/systemd/system/brain.service` | Runs `brain serve` as the unprivileged `brain` user |
| `/etc/brain/brain.env` | Settings and the **API token** (root only) |
| `/etc/brain/tls/` | With `--with-https`: `ca.crt` (install on devices), `server.crt/key` |
| `/srv/brain/vault` | Your notes and `attachments/`; `.brain/` holds the index, settings and secrets |
| `/srv/brain/models/`, `/usr/local/bin/whisper-cli` | With `--with-whisper` |

### 4. Check it

```bash
systemctl status brain
curl -s http://127.0.0.1:7777/api/health
journalctl -u brain -f
sudo grep BRAIN_TOKEN /etc/brain/brain.env
```

**Mesh VPN (NetBird, Tailscale):** allow TCP **7777** (and **7443** with
HTTPS) to the server in the VPN's access policy, and connect each device to
the VPN.

## Use it: web app

Open `http://<server-ip>:7777` (or `https://<server>:7443`) in any browser and
paste the API token. It stays in that browser.

- **Today:** your briefing, stats, open tasks, research, ideas, agent activity.
- **Inbox:** captures with the AI's folder suggestion. Tap **File**.
- **Notes:** browse by folder, read, edit (Markdown), see backlinks and
  **History** (restore any nightly version).
- **Ask:** chat with your notes; attach a photo to ask about it.
- **Agents:** schedules, run now, edit instructions, recent runs.
- **Email:** what came in, what needs a reply, and **Draft reply**.
- **Settings:** theme, models, notifications, email account, backups, HTTPS.
- **Capture** (the + button, or press `c`): text, a link (clipped), photos,
  PDFs, audio files, or record a voice memo in the browser.

**Install it as an app:** Android Chrome → menu → *Install app*; iPhone
Safari → Share → *Add to Home Screen*; desktop Chrome/Edge → the install
icon. The installed app has shortcuts (Capture, Voice memo, Ask, Inbox), shows
up in the share sheet on Android, and keeps opening when the VPN is down.
Notifications, the microphone and installing need HTTPS (see below);
everything else works over plain HTTP on a private network.

## Optional: Mac and Android apps

Both apps are clients only: nothing runs on the device, and everything they
show comes from the server.

**Mac** (macOS 14+, Apple silicon): `cd macos && ./build.sh --install`, open
**Second Brain**, then Settings (⌘,) → server URL + token. Menu-bar quick
capture (⇧⌘K), command palette (⌘K), Inbox, graph, voice dictation. The
globe button in the sidebar opens the web app for email and backups.
**Pair a phone…** shows a QR code the Android app scans, so the token is
never typed.

**Android** (10+): install `SecondBrain-<version>.apk` from the
[latest release](../../releases), then Settings → **Scan pairing code from
the Mac** (or type the URL and token). Includes:
- Share sheet: share text, links (clipped), photos, recordings, PDFs.
- Home-screen **widget** (Note / Voice memo) and a **quick-settings tile**.
- Live updates while open; optional agent notifications (checked every 15
  minutes, no extra app).

Android allows plain `http://` only to private and VPN addresses (`10.x`,
`172.16–31.x`, `192.168.x`, `100.64.0.0/10`).

## Daily briefing, inbox sorting and web clips

**Daily briefing.** The *Daily Briefing* agent (added to every vault, on by
default) writes `daily/<date> Today ….md` each morning at 07:00: the top three
things for today, what came in (grouped by theme, with links), email that
needs you, how many notes wait in the inbox, and your most important open
tasks. Change the time or instructions in Agents. It only reads your own
notes.

**Inbox sorting.** Every capture lands in `inbox/`. In the background, the
AI suggests a folder (preferring ones you already have), tags and a title.
**File** moves the note there; **Change** lets you edit the suggestion first.
Reserved folders (`agents`, `attachments`, `daily`, `email`, `inbox`) are
never suggested.

**Web clips and PDFs.** A capture that's only a link becomes a clip in
`clips/`: the server fetches the page, keeps its readable text and writes a
TL;DR, key points and "worth remembering". A link to a PDF stores the PDF in
`attachments/` and reads it with `pdftotext`. PDFs attached to a capture are
summarized the same way. Scanned PDFs have no text layer; send them as photos
instead.

## Email

Settings → **Email** in the web app. The server:

1. Checks the mailbox over IMAP every few minutes, **read-only** (nothing is
   marked as read or moved).
2. Saves each new message as a note in `email/` without the quoted thread,
   with an AI **summary**, **action items** and whether it **needs a reply**
   (tagged `needs-reply`). The briefing lists those.
3. On request (**Draft reply** on an email note), writes a reply from the
   email, your related notes and your instructions, and saves it in your
   mailbox's **Drafts** folder. Review and send it from your normal mail app.
   **Second Brain never sends mail.**

| Provider | IMAP server | Notes |
|---|---|---|
| Spacemail (Spaceship) | `mail.spacemail.com`, SSL/TLS, 993 | Full address as username |
| Gmail / Google Workspace | `imap.gmail.com`, 993 | Needs 2-step verification and an [app password](https://myaccount.google.com/apppasswords) |
| Outlook / Microsoft 365 | `outlook.office365.com`, 993 | Only if your tenant still allows IMAP with an app password |
| Fastmail, iCloud, Zoho, cPanel hosts … | see your provider | App password where offered |

The first check imports the last 7 days (configurable). Add senders to
*Skip* (e.g. `noreply@`, `newsletter`) to save AI time. The password is
stored only on the server in `<vault>/.brain/secrets.json` (mode 600), never
returned by the API and never included in backups.

## Agents

Each agent is a note in `agents/`: the frontmatter configures it and the body
is its standing instructions. Edit them in the web app, the Mac app, Obsidian
or vim.

```markdown
---
title: Competitor Watch
kind: research          # research | muse | prompt | briefing
every: 6h               # 30m, 2h, daily, weekly …   or:  at: "07:00"
max_items: 3
sources:
  - https://competitor.com/blog/feed
  - https://www.reddit.com/r/yourindustry/.rss
enabled: true
---
Our company sells … to …. Flag pricing changes and new offers.
```

| Kind | What it does | Writes to |
|---|---|---|
| `research` | Reads new items from RSS/Atom feeds and writes a briefing per article (TL;DR, key points, why it matters, content angles) | `feed/` |
| `muse` | Reads recent notes and proposes ideas, citing the notes behind each | `ideas/` |
| `prompt` | Searches your notes for `query`, then follows the instructions (weekly brief, pipeline review …) | `reports/` |
| `briefing` | The morning summary described above | `daily/` |

`at: "HH:MM"` runs an agent once a day at that time; otherwise `every` sets
the interval. Starter agents (Oracle, Muse, Weekly Growth Brief) are
**paused** until you describe your business in their instructions.
Guardrails: research only summarizes text it actually fetched; one agent runs
at a time; feed failures are reported with the run.

## Models, vision and audio

Settings → **AI models** (web, Mac, Android) or `brain models` on the server:

| Role | Used for | Suggested on a CPU |
|---|---|---|
| Chat | Ask, reply drafts | `qwen3:4b-instruct`; 7–8B instruct on 16 GB |
| Background work | Agents, inbox sorting, clip/PDF and email summaries | `qwen3:1.7b` or `llama3.2:3b` (much faster) |
| Vision | Photo descriptions, image questions | `qwen3-vl:4b`, `gemma3:4b` |
| Embeddings | Semantic search (`BRAIN_EMBED_MODEL`) | `nomic-embed-text` |

Choices apply at once to every device and are saved in
`<vault>/.brain/settings.json`. Install more with `ollama pull <model>`.

**Photos** captured or shared get an *Image description* with any readable
text. **Voice memos** (recorded in the web app, the Mac app or Android, or an
audio file) are converted with ffmpeg and transcribed by whisper.cpp on the
server; a memo with no typed text is titled from its first sentence.

## Making background work fast

On a CPU, reading the prompt is most of the time an agent takes. 0.3:

- uses the **Background work** model for agents, sorting and summaries, so a
  1–2B model can do that while chat keeps the better model;
- reads at most ~4,000 characters of each article and caps summary length;
- keeps `BRAIN_NUM_CTX=4096` on GPU-less machines (installer default).

A 1–2B background model is several times faster than a 4B one on the same
CPU; summaries are a little plainer, which is usually a good trade for
scheduled work.

## Notifications

You're told when an agent finishes (with how many notes), when your briefing
is ready, and when something fails.

- **Web app:** Settings → Notifications → *Turn on for this device* (needs
  HTTPS). Uses standard Web Push: the server encrypts each message itself
  (RFC 8291, VAPID keys in `.brain/push.json`); the browser's own push service
  only delivers it.
- **Android app:** Settings → *Tell me when agents finish*.
- **ntfy** (optional): put a topic URL in Settings for any device with the
  [ntfy](https://ntfy.sh) app or a self-hosted ntfy. Set `BRAIN_PUBLIC_URL`
  so a tap opens the note.

## HTTPS

Mesh VPNs give your server a name but no publicly trusted certificate, and
browsers only allow notifications, the microphone and app install on HTTPS
pages. `sudo ./install.sh --with-https` creates a private certificate
authority on the server and a certificate for its names and IPs, and serves
HTTPS on port 7443 (plain HTTP on 7777 keeps working). Then, once per device:

1. Download the certificate: `http://<server>:7777/ca.crt` (or Settings →
   HTTPS in the web app).
2. Install it:
   - **Android:** Settings → Security → Encryption & credentials → Install a
     certificate → CA certificate.
   - **Mac:** open it, then in Keychain Access set it to *Always Trust*.
   - **iPhone/iPad:** install the profile, then Settings → General → About →
     Certificate Trust Settings → enable it.
   - **Windows:** double-click → Install → Local machine → *Trusted Root
     Certification Authorities*.
3. Open `https://<server>:7443`.

The CA key never leaves `/etc/brain/tls` (root only). Re-running the
installer renews the server certificate and keeps the CA, so devices don't
need to trust a new one. Have a real domain? Point `BRAIN_TLS_DIR` at a
directory with a `server.crt`/`server.key` from Let's Encrypt (e.g. certbot
with a DNS challenge) instead.

## Themes

Settings → **Theme**. The choice is stored on the server, so it restyles the
web, Mac and Android apps together. Built in: Neon Command, Midnight,
Dracula, Nord, Forest, Synthwave, Solarized Dark, High Contrast, Daylight,
Paper and Solarized Light. Add your own as a JSON file on the server; see
[`docs/THEMES.md`](docs/THEMES.md).

## Backups and history

Every night (03:00 by default; Settings → Backups) the server commits the
vault to a git repository inside it. Every note's **History** shows its
versions; **Restore** puts one back (after backing up the current one, so a
restore can be undone). `.brain/` (index, settings, secrets) is excluded.

**Off-site copy:** add a remote named `origin`, and each snapshot is pushed:

```bash
sudo -u brain git -C /srv/brain/vault remote add origin git@github.com:you/brain-backup.git   # a PRIVATE repo
sudo -u brain mkdir -p -m 700 /srv/brain/.ssh
sudo -u brain ssh-keygen -t ed25519 -f /srv/brain/.ssh/id_ed25519 -N ''   # add the .pub as a deploy key with write access
```

Also back up `/etc/brain/brain.env` (your token) and, if you publish the
Android app, its signing key.

## Configuration reference

`/etc/brain/brain.env`; after editing, `sudo systemctl restart brain`. Each has
a `brain serve` flag too.

| Variable | Default | Meaning |
|---|---|---|
| `BRAIN_VAULT` | `/srv/brain/vault` | Markdown vault |
| `BRAIN_ADDR` | `0.0.0.0:7777` | HTTP listen address |
| `BRAIN_TOKEN` | generated | Bearer token; **required** off localhost |
| `BRAIN_TLS_DIR` | empty | Directory with `server.crt`/`server.key` (and `ca.crt`); turns HTTPS on |
| `BRAIN_TLS_ADDR` | `0.0.0.0:7443` | HTTPS listen address |
| `BRAIN_PUBLIC_URL` | empty | How devices reach the web app, for links in ntfy notifications |
| `OLLAMA_URL` | `http://127.0.0.1:11434` | Ollama endpoint (can be another machine) |
| `BRAIN_CHAT_MODEL` | `qwen3:4b-instruct` | Chat model until one is picked in Settings |
| `BRAIN_VISION_MODEL` | empty | Vision model until one is picked |
| `BRAIN_EMBED_MODEL` | `nomic-embed-text` | Embeddings; changing it re-embeds everything once |
| `BRAIN_NUM_CTX` | `4096` without a GPU | Context window |
| `BRAIN_WHISPER_MODEL` | empty (audio off) | whisper.cpp model file |
| `BRAIN_WHISPER`, `BRAIN_FFMPEG`, `BRAIN_PDFTOTEXT` | on PATH | Tool paths |
| `BRAIN_WHISPER_LANG` | `auto` | Spoken language (`en`, `nl` …) |
| `BRAIN_NO_AGENTS` | unset | Any value disables scheduled agents |

The HTTP API is documented in [`docs/API.md`](docs/API.md).

## CLI and terminal app

```bash
brain tui                                   # full-screen terminal app (works over SSH)
brain capture "call the supplier - [ ] by Friday"
brain capture https://example.com/article   # web clip
brain ask "what did Oracle find about pricing this week?"
brain search "webinar"
brain agents ; brain run "Daily Briefing"
brain models ; brain models chat qwen3:8b-instruct
brain tls --dir /etc/brain/tls my-server.netbird.cloud 100.64.1.2
brain reindex ; brain version
```

Client commands take `--server` / `--token` or `BRAIN_SERVER` / `BRAIN_TOKEN`.

## Upgrading

- **Server:** new tarball, then `sudo ./install.sh` again with your flags.
  Settings, token and notes are kept. 0.3 adds the web app, so after
  upgrading just open the server's address in a browser.
- **Mac:** `git pull && cd macos && ./build.sh --install`. 0.3 removed the
  Mac app's built-in "This Mac" server: point it at your server instead.
- **Android:** install the new APK over the old one (same signing key).

## Uninstalling

```bash
sudo systemctl disable --now brain
sudo rm -f /etc/systemd/system/brain.service /usr/local/bin/brain /usr/local/bin/whisper-cli /etc/profile.d/brain.sh
sudo systemctl daemon-reload
# Only when you're sure; this deletes your notes, token and certificates:
sudo rm -rf /srv/brain /etc/brain && sudo userdel brain
```

## Security

- Every `/api/` request needs `Authorization: Bearer <token>`; the server
  refuses to listen off localhost without one. The token is 256 random bits.
  The web app's files are public (they contain no data).
- The service runs as an unprivileged user with `NoNewPrivileges`,
  `ProtectSystem=strict`, `ProtectHome` and write access only to `/srv/brain`.
- Keep ports 7777/7443 on a private network or VPN; don't expose them to the
  internet.
- Web clips refuse loopback and link-local addresses, so a link can't make
  the server read its own services (Ollama, cloud metadata).
- The web app sets a strict Content-Security-Policy, renders Markdown with
  everything escaped and only allows `http(s)`/`mailto` links.
- The email password and push keys live in `<vault>/.brain/` (mode 600) and
  are never returned by the API or committed to backups. Email is read-only;
  replies are only ever saved as drafts.
- Never commit `brain.env`, `android/keystore/` or `android/keystore.properties`.

## Troubleshooting

| Symptom | Fix |
|---|---|
| `✗ brain server failed to start` | `journalctl -u brain -n 50` |
| Browser/app times out | Device not on the VPN, or the VPN policy doesn't allow 7777/7443 to the server |
| *Unauthorized* | Compare the token's **check** code (web: login screen; Mac: Settings; Android: under the token field) with another device's. Use **Pair a phone…** to avoid typing it. |
| Notifications / Record button don't work in the browser | The page isn't HTTPS; see [HTTPS](#https) |
| HTTPS warning in the browser | The device doesn't trust `ca.crt` yet, or you used a name not in the certificate (`--https-names=…`) |
| Inbox shows *Waiting for a suggestion* for long | The AI is busy (agents run first); a smaller Background work model helps |
| Clip says *almost no readable text* | The page needs a login or JavaScript; paste the text instead |
| PDF says *no text layer* | It's a scan: share it as photos |
| Email *login failed* | Use an app password; check host/port/security in Settings → Email → Test connection |
| No email notes appear | `last_error` in Settings → Email; the mailbox name is case-sensitive (`INBOX`) |
| Backups say *git isn't installed* | `sudo apt install git` (the installer does this) |
| Agents produce nothing | They start paused: add instructions and enable them |
| Replies are slow | CPU server: small Background work model, `BRAIN_NUM_CTX=4096`, instruct (non-thinking) models |
| Android "App not installed" on update | The APK was signed with a different key; uninstall once |

## Building from source

Go 1.26+; Swift (Xcode Command Line Tools) for Mac; JDK 17+ and the Android
SDK for Android.

```bash
cd server && make test && make package     # → dist/brain-ubuntu-<version>.tar.gz
cd macos && ./build.sh                       # → macos/dist/Second Brain.app
cd android && ./gradlew test assembleRelease # → app/build/outputs/apk/release/app-release.apk
```

The web app is plain HTML/CSS/JavaScript in `server/internal/webui/static/`,
embedded in the binary; there's no build step. Release APKs are signed with
`android/keystore.properties` (`storeFile`, `storePassword`, `keyAlias`,
`keyPassword`), which you create and never commit.

### Publishing a release

```bash
V=0.3.0
cd server && make package && cd ..
cp android/app/build/outputs/apk/release/app-release.apk SecondBrain-$V.apk
shasum -a 256 server/dist/brain-ubuntu-$V.tar.gz SecondBrain-$V.apk > SHA256SUMS.txt
gh release create v$V server/dist/brain-ubuntu-$V.tar.gz SecondBrain-$V.apk SHA256SUMS.txt --title "Second Brain $V"
```

## Repository layout

```
server/   Go: cmd/brain · internal/{vault,index,brain,ai,agents,api,mail,push,tlsutil,web,webui,audio,client,tui}
          internal/webui/static: the web app · deploy/: install.sh, brain.service
macos/    SwiftUI client (Swift Package)
android/  Kotlin + Jetpack Compose client
docs/     API.md (HTTP API) · THEMES.md (custom themes)
```

## Contributing

Issues and pull requests are welcome. Please run `make test` and
`go test -race ./...` (server) and `./gradlew test` (Android), and keep the
web app dependency-free.
Ideas that fit: more agent kinds, CalDAV calendars in the briefing, more
themes.

## License

[MIT](LICENSE). Free to use, change and share, including commercially.
