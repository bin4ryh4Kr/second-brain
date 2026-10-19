# Second Brain

A local-first, AI-powered second brain with automation agents, inspired by the
"Agent OS" idea: **one shared memory** that every agent reads and writes,
reachable from a native Mac app, a terminal app on your Ubuntu server, and a
native Android app. All AI runs on your own machines through Ollama. No cloud
services, no telemetry, and your notes stay plain Markdown files.

```
            ┌──────────── Ubuntu server (hub) ─────────────┐
            │  brain serve: vault · index · agents · API   │
            │  brain tui: terminal app (works over SSH)    │
            └───────▲──────────────────────▲───────────────┘
                    │  Tailscale / NetBird / LAN
     macOS app (SwiftUI)             Android app (Kotlin/Compose)
     bundles its own server for
     "This Mac" mode
```

## Contents

- [Features](#features)
- [Downloads](#downloads)
- [Install: Ubuntu server](#install-ubuntu-server)
- [Install: Mac app](#install-mac-app)
- [Install: Android app](#install-android-app)
- [Connecting the apps to the server](#connecting-the-apps-to-the-server)
- [Configuration reference](#configuration-reference)
- [Models, vision and audio](#models-vision-and-audio)
- [Agents](#agents)
- [CLI and terminal app](#cli-and-terminal-app)
- [Upgrading](#upgrading)
- [Backups](#backups)
- [Uninstalling](#uninstalling)
- [Security](#security)
- [Troubleshooting](#troubleshooting)
- [Building from source](#building-from-source)
- [Repository layout](#repository-layout)
- [Design](#design)
- [Hardware notes](#hardware-notes)

## Features

| Area | Status |
|---|---|
| **Vault**: plain Markdown + `[[wikilinks]]`, Obsidian-compatible | ✅ |
| **Search**: keyword (SQLite FTS5) + semantic (Ollama embeddings), blended | ✅ |
| **Chat** with your notes, with cited sources | ✅ Mac, Android, terminal, CLI |
| **Switch models** live from the apps (chat + vision), saved on the server | ✅ Mac, Android, CLI |
| **Vision**: ask about photos in chat; captured photos get a searchable description + their text | ✅ Mac, Android (share sheet too) |
| **Voice memos**: record or share audio, transcribed on your server by whisper.cpp | ✅ Mac, Android (share sheet too) |
| **Agents** (Oracle research, Muse ideas, prompt agents) on schedules | ✅ |
| **Mission Control** dashboard: stats, research, ideas, tasks, agent runs | ✅ Mac, Android, terminal |
| **Graph** of linked notes | ✅ Mac |
| **Voice**: on-device dictation + spoken answers | ✅ Mac, Android |
| Photos and recordings shown inside notes (`![[attachments/…]]`, Obsidian-compatible) | ✅ Mac, Android |
| **Quick capture**: menu bar (Mac), share sheet (Android), `brain capture` | ✅ |
| Ubuntu installer + hardened systemd service | ✅ Ubuntu 26.04 (amd64 + arm64) |

## Downloads

Prebuilt installers are attached to each
[GitHub Release](../../releases) rather than committed to the repo:

| File | For |
|---|---|
| `brain-ubuntu-<version>.tar.gz` | Ubuntu server: binaries for amd64 + arm64, `install.sh`, systemd unit |
| `SecondBrain-<version>.apk` | Android 10+ phones, signed release build |
| `SHA256SUMS.txt` | Checksums for both |

The Mac app isn't distributed as a binary because it's unsigned. Build it in one
command; see [Install: Mac app](#install-mac-app).

> **Private repo?** Release downloads need GitHub authentication. Use
> `gh release download` (shown below) instead of `curl`/`wget`, or download on
> your Mac and copy the file across.

## Install: Ubuntu server

**Requirements:** Ubuntu 22.04 or newer (tested on 26.04), x86_64 or arm64,
`sudo`, about 4 GB free disk with Ollama models (8 GB RAM minimum, 16 GB recommended).

### 1. Get the package onto the server

Pick one:

```bash
# A) On the server, with the GitHub CLI logged in (gh auth login)
gh release download --repo bin4ryh4Kr/second-brain --pattern 'brain-ubuntu-*.tar.gz' --pattern SHA256SUMS.txt
sha256sum --ignore-missing -c SHA256SUMS.txt

# B) From your Mac, copy a downloaded or locally built package
scp brain-ubuntu-0.2.0.tar.gz you@server:

# B2) If every SSH connection triggers an SSO login (e.g. NetBird SSH),
#     stream it over a single connection instead of scp:
ssh you@server 'cat > brain-ubuntu-0.2.0.tar.gz' < brain-ubuntu-0.2.0.tar.gz
```

### 2. Run the installer

```bash
tar xzf brain-ubuntu-0.2.0.tar.gz
cd brain-ubuntu
sudo ./install.sh --with-ollama --with-vision --with-whisper   # add --laptop on a laptop used as a server
```

| Flag | What it does |
|---|---|
| `--with-ollama` | Installs Ollama from ollama.com, tunes it for CPU inference (one request at a time, models kept warm for 30 min) and pulls `qwen3:4b-instruct` + `nomic-embed-text` (~2.8 GB). Skip it if Ollama runs on another machine. |
| `--with-vision` | Pulls `qwen3-vl:4b` (~3.3 GB) and sets it as `BRAIN_VISION_MODEL`, so photos get described. Needs Ollama on this machine. |
| `--with-whisper` | Installs ffmpeg, builds whisper.cpp 1.9.5 (static, tuned for this CPU, a few minutes) and downloads the speech model to `/srv/brain/models` with a SHA-256 check. Voice memos then get transcribed. |
| `--whisper-model=M` | `tiny`, `base` (default, 148 MB, fine for clear speech), `small` (488 MB, noticeably better, ~3× slower) or `medium` (1.5 GB). Implies `--with-whisper`. |
| `--laptop` | Keeps serving with the lid closed and masks suspend/hibernate. Takes effect after a reboot. |

### 3. What gets installed

| Path | Purpose |
|---|---|
| `/usr/local/bin/brain` | Server, terminal app and CLI (single static binary) |
| `/usr/local/bin/whisper-cli`, `/srv/brain/models/` | Speech-to-text, with `--with-whisper` |
| `/etc/systemd/system/brain.service` | Runs `brain serve` as the unprivileged `brain` user, restarts on failure |
| `/etc/brain/brain.env` | Settings and the **API token** (mode 600, root only) |
| `/srv/brain/vault` | Your notes (Markdown), `attachments/` (photos, recordings), the search index and model choices (`.brain/`) |
| `/etc/profile.d/brain.sh` | Sets `BRAIN_SERVER` so `brain tui` finds the local server |

The installer is idempotent. Re-running it upgrades the binary and keeps your
existing `brain.env`, token and vault.

### 4. Check it

```bash
systemctl status brain                 # should be "active (running)"
curl -s http://127.0.0.1:7777/api/health
journalctl -u brain -f                 # live logs
sudo grep BRAIN_TOKEN /etc/brain/brain.env   # the token for the apps
```

## Install: Mac app

**Requirements:** macOS 14+, Apple silicon, Go 1.26+, Xcode Command Line Tools
(full Xcode not required), [Ollama](https://ollama.com).

```bash
ollama pull qwen3:4b-instruct && ollama pull nomic-embed-text
cd macos && ./build.sh --install       # builds "Second Brain.app" and copies it to /Applications
```

Open **Second Brain** from Applications. It runs in one of two modes:

- **This Mac:** starts its own bundled server with your vault at `~/Brain`.
- **Remote server:** connects to your Ubuntu hub (see below).

On first run it seeds three starter agents and a Welcome note. Agents start
**paused** until you describe your company in their instructions.
Shortcuts: Settings **⌘,** · Command palette **⌘K** · Quick capture **⇧⌘K** or the menu bar icon.

## Install: Android app

**Requirements:** Android 10 (API 29) or newer.

1. Download `SecondBrain-<version>.apk` from the [latest release](../../releases)
   (or build it, see [Building from source](#building-from-source)).
2. Install it:
   - **On the phone:** open the APK and allow "install unknown apps" for your file manager or browser once.
   - **From a computer:** `adb install -r SecondBrain-0.2.0.apk`
3. Enter your server URL and token (next section).

Share text from any app to **Second Brain** to capture it to your inbox.

## Connecting the apps to the server

You need two things: the **server URL** and the **API token**.

```bash
# on the server
sudo grep BRAIN_TOKEN /etc/brain/brain.env
ip -brief addr          # find the LAN / Tailscale / NetBird address
```

| App | Where |
|---|---|
| Mac | Settings → Remote server → `http://<server-ip>:7777` + token. The token is stored in the Keychain. |
| Android | First launch, or Settings → server URL + token. Stored encrypted with the Android Keystore. |
| Terminal | `export BRAIN_TOKEN=…` then `brain tui`, or pass `--server` / `--token` |

Android allows plain `http://` only to private addresses (LAN `10.x`,
`172.16–31.x`, `192.168.x`, and the `100.64.0.0/10` range used by Tailscale and NetBird).
For anything public, put the server behind HTTPS.

## Configuration reference

Server settings live in `/etc/brain/brain.env`. After editing, run
`sudo systemctl restart brain`. Each variable also has a command-line flag on
`brain serve`.

| Variable | Flag | Default | Meaning |
|---|---|---|---|
| `BRAIN_VAULT` | `--vault` | `~/Brain` (installer: `/srv/brain/vault`) | Markdown vault directory |
| `BRAIN_ADDR` | `--addr` | `127.0.0.1:7777` (installer: `0.0.0.0:7777`) | Listen address. Use your tailnet IP to expose it only over the VPN. |
| `BRAIN_TOKEN` | – | none | Bearer token. **Required** for any non-localhost address; the server refuses to start without it. |
| `OLLAMA_URL` | `--ollama` | `http://127.0.0.1:11434` | Ollama endpoint. Can point at another machine. |
| `BRAIN_CHAT_MODEL` | `--chat-model` | `qwen3:4b-instruct` | Chat and agent model. A choice made in the apps overrides it. |
| `BRAIN_VISION_MODEL` | `--vision-model` | empty | Model that reads images. Empty = the chat model if it can see. A choice made in the apps overrides it. |
| `BRAIN_EMBED_MODEL` | `--embed-model` | `nomic-embed-text` | Embedding model for semantic search. Changing it re-embeds every note once (automatic). |
| `BRAIN_WHISPER_MODEL` | `--whisper-model` | empty (audio off) | whisper.cpp model file; setting it turns transcription on |
| `BRAIN_WHISPER` | `--whisper` | `whisper-cli` | whisper.cpp CLI binary |
| `BRAIN_WHISPER_LANG` | `--whisper-lang` | `auto` | Spoken language (`auto`, `en`, `nl`, `de` …). A fixed language is faster and more accurate. |
| `BRAIN_FFMPEG` | – | `ffmpeg` | ffmpeg binary, used to convert recordings for whisper |
| `BRAIN_NUM_CTX` | `--num-ctx` | `8192` (installer: `4096` without a GPU) | Context window |
| `BRAIN_NO_AGENTS` | `--no-agents` | unset | Any value disables scheduled agents |
| `BRAIN_SERVER` | `--server` | `http://127.0.0.1:7777` | Client commands only: which server to talk to |

**Using your Mac's Ollama from the server:** on the Mac run
`OLLAMA_HOST=0.0.0.0 ollama serve`, then set `OLLAMA_URL=http://<mac-vpn-ip>:11434`
in `brain.env`.

The HTTP API is documented in [`docs/API.md`](docs/API.md).

## Models, vision and audio

**Switching models.** Mac → Settings → *AI models*, Android → Settings → *AI
models*, or `brain models chat <name>` on the server. The lists show what
Ollama has installed on the server and what each model can do, so you can't
pick an embedding model for chat or a text-only model for images. The switch
applies at once for every device and survives restarts: it's saved in
`<vault>/.brain/settings.json`, which overrides `brain.env` (delete the file
to go back to `brain.env`). Install more models on the server with
`ollama pull <model>`; they appear in the apps straight away.

```bash
brain models                         # what's installed and in use
brain models chat qwen3:8b-instruct  # switch the chat model
brain models vision qwen3-vl:4b      # or: brain models vision auto
```

**Vision.** Attach a photo in chat (paperclip / photo button, or drag one onto
the Mac window) to ask about it. Photos added to a capture, or shared from
the gallery to Second Brain on Android, are stored in `attachments/` and get
an **Image description**: a summary, the details, and any readable text
(receipts, whiteboards, screenshots, documents), so search and chat can find
them later. Apps shrink photos to 1280 px before uploading. Good small vision
models: `qwen3-vl:4b` (3.3 GB) or `gemma3:4b`; on a CPU-only server a
description takes about a minute.

**Audio.** Record a voice memo in the capture window (Mac and Android) or share
an audio file to Second Brain. The server converts it with ffmpeg and
transcribes it with whisper.cpp; the transcript lands in the note, and a memo
with no typed text is titled from its first sentence. Nothing leaves your
server. Dictation (the mic button) is separate and runs on the device:
Apple's on-device recognizer on the Mac, and on Android the on-device
recognizer (Android 12+) or the offline speech service, controlled by
Settings → *On-device dictation only*. Both apps can read answers aloud.

**Audio in "This Mac" mode:** `brew install whisper-cpp ffmpeg`, then download
the model where the app looks for it:

```bash
mkdir -p ~/Library/Application\ Support/SecondBrain
curl -L -o ~/Library/Application\ Support/SecondBrain/ggml-base.bin \
  https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin
```

## Agents

Each agent is a note in `agents/`. Its frontmatter is the configuration and
its body is the standing instructions. Edit it in the Mac app (Agents),
Obsidian or vim; changes apply on the next run.

```markdown
---
title: Competitor Watch
kind: research          # research | muse | prompt
every: 6h               # 30m, 2h, daily, weekly …
max_items: 5
sources:
  - https://competitor.com/blog/feed
  - https://www.reddit.com/r/yourindustry/.rss
enabled: true
---
Our company sells … to …. Flag pricing changes and new offers.
```

| Kind | What it does | Writes to |
|---|---|---|
| `research` | Pulls RSS/Atom feeds, reads each new article, writes a briefing note (TL;DR, key points, why it matters, content angles) | `feed/` |
| `muse` | Reads the last `lookback` of notes and proposes ideas, citing the notes behind each | `ideas/` |
| `prompt` | Searches your brain for `query`, then follows the instructions (weekly brief, pipeline review, SOP drafts …) | `reports/` |

**First thing to do:** describe your company in the instructions of Oracle,
Muse and Weekly Growth Brief, and replace Oracle's sources with feeds from
your industry. Until then, the ideas will be generic.

Built-in guardrails:
- Research agents only summarize text they actually fetched. Headline-only items are saved as links, with no AI summary.
- One agent runs at a time, to protect an 8 GB machine.
- Agent-written checkboxes don't flood your to-do list.

## CLI and terminal app

```bash
brain tui                                   # full-screen terminal app (works over SSH)
brain capture "call the supplier about Q4 pricing - [ ] by Friday"
echo "long text" | brain capture
brain ask "what did Oracle find about pricing this week?"
brain search "webinar"
brain agents                                # list agents and their next run
brain run Oracle                            # run one now
brain models                                # list models; brain models chat|vision <name> to switch
brain reindex                               # rebuild the search index from the vault
brain version
```

Client commands accept `--server URL` and `--token TOKEN`, or read
`BRAIN_SERVER` / `BRAIN_TOKEN` from the environment.

## Upgrading

- **Server:** get the new tarball, then run `sudo ./install.sh` again (with the
  same flags, plus any new ones such as `--with-whisper`). Settings, token and
  vault are kept; new settings are added to `brain.env` without touching yours.
- **Mac:** `git pull && cd macos && ./build.sh --install`
- **Android:** install the new APK over the old one. Updates only install if both
  are signed with the **same key** (see [Backups](#backups)).

## Backups

| What | Where | Why |
|---|---|---|
| Your notes | `/srv/brain/vault` (server) or `~/Brain` (Mac) | Everything you've written. Plain Markdown, so any file backup or git works. The `.brain/` folder is just the index and can be rebuilt with `brain reindex`. |
| Server settings + token | `/etc/brain/brain.env` | Losing it means issuing a new token to every app. |
| Android signing key | `android/keystore/` + `android/keystore.properties` | **Kept out of git on purpose.** Without it you can't publish updates that install over the existing app; users would have to uninstall and lose app data. |

## Uninstalling

Server:

```bash
sudo systemctl disable --now brain
sudo rm -f /etc/systemd/system/brain.service /usr/local/bin/brain /usr/local/bin/whisper-cli /etc/profile.d/brain.sh
sudo systemctl daemon-reload
# Only when you're sure; this deletes your notes and token:
sudo rm -rf /srv/brain /etc/brain && sudo userdel brain
# If installed with --laptop:
sudo rm /etc/systemd/logind.conf.d/50-brain-server.conf
sudo systemctl unmask sleep.target suspend.target hibernate.target hybrid-sleep.target
```

Mac: delete `/Applications/Second Brain.app` (your vault in `~/Brain` stays).

## Security

- The API requires `Authorization: Bearer <token>` whenever a token is set, and
  the server **refuses to listen on a non-localhost address without one**.
- The token is 256 bits from `/dev/urandom`, stored root-only in `/etc/brain/brain.env`.
- The systemd service runs as an unprivileged `brain` user with `NoNewPrivileges`,
  `ProtectSystem=strict`, `ProtectHome` and write access only to `/srv/brain`.
- Traffic is plain HTTP. Keep port 7777 on a private network or VPN (Tailscale,
  NetBird, WireGuard), or put it behind a TLS reverse proxy. Don't expose it to
  the internet directly. To restrict it, set `BRAIN_ADDR` to the VPN IP or
  firewall it: `sudo ufw allow in on <vpn-interface> to any port 7777`.
- Never commit `brain.env`, `android/keystore/` or `android/keystore.properties`;
  `.gitignore` already excludes the latter two.

## Troubleshooting

| Symptom | Fix |
|---|---|
| `✗ brain server failed to start` | `journalctl -u brain -n 50`. Usually a bad value in `brain.env` or port 7777 already in use. |
| `refusing to listen on a non-local address without BRAIN_TOKEN set` | Set `BRAIN_TOKEN` in `brain.env`, or bind to `127.0.0.1`. |
| Log shows `warning: … search falls back to keywords` | Ollama is unreachable or a model is missing: `curl $OLLAMA_URL/api/tags`, then `ollama pull qwen3:4b-instruct && ollama pull nomic-embed-text`. |
| Apps say *unauthorized* | The token doesn't match `brain.env`; re-copy it, with no spaces. |
| Android refuses the URL | `http://` is only allowed to private/VPN addresses; use the LAN/VPN IP or HTTPS. |
| Android "App not installed" on update | The APK was signed with a different key; restore the original keystore. |
| Agents produce nothing | They start paused. Add instructions and set `enabled: true`. |
| Replies are very slow | CPU-only server: keep `BRAIN_NUM_CTX=4096` and an *instruct* (non-thinking) 4B model, or point `OLLAMA_URL` at a faster machine. |
| Search misses new notes | `brain reindex`, or `POST /api/sync`. |
| Photos say *No vision model* | Pick one in Settings → AI models, or `ollama pull qwen3-vl:4b` on the server first. |
| Voice memos say *audio transcription is off* | Re-run the installer with `--with-whisper` (server) or see *Audio in "This Mac" mode*. |
| Transcripts in the wrong language | Set `BRAIN_WHISPER_LANG=en` (or yours) in `brain.env`; `base` is weaker at guessing, try `--whisper-model=small`. |
| Search got worse after changing `BRAIN_EMBED_MODEL` | Re-embedding runs in the background; watch `pending_embeds` in `/api/status`. |

## Building from source

Toolchain: Go 1.26+, Swift (Xcode CLT) for the Mac app, JDK 17+ and the
Android SDK (`ANDROID_HOME`) for Android.

```bash
# Server
cd server
make test                  # go vet + tests
make build                 # ./brain for this machine
make run                   # serve with ~/Brain as the vault
make package               # → dist/brain-ubuntu-0.2.0.tar.gz (amd64 + arm64 + installer)

# Mac app
cd macos && ./build.sh     # → macos/dist/Second Brain.app (add --install for /Applications)

# Android
cd android && ./gradlew test assembleRelease
# → app/build/outputs/apk/release/app-release.apk
```

Release APKs are signed using `android/keystore.properties`
(`storeFile`, `storePassword`, `keyAlias`, `keyPassword`), which you create
yourself and never commit.

### Publishing a release

```bash
V=0.2.0
cd server && make package && cd ..
cp android/app/build/outputs/apk/release/app-release.apk SecondBrain-$V.apk
shasum -a 256 server/dist/brain-ubuntu-$V.tar.gz SecondBrain-$V.apk > SHA256SUMS.txt
gh release create v$V server/dist/brain-ubuntu-$V.tar.gz SecondBrain-$V.apk SHA256SUMS.txt \
  --title "Second Brain $V" --notes-file -
```

## Repository layout

```
server/   Go: cmd/brain (serve, tui, CLI) · internal/{vault,index,brain,ai,agents,api,client,tui}
          deploy/ install.sh + brain.service · Makefile
macos/    SwiftUI app (Swift Package) · build.sh bundles the Go server into the .app
android/  Kotlin + Jetpack Compose app (Gradle)
docs/     HTTP API reference
```

## Design

Both apps share one "Neon Command" design system: near-black surfaces, neon
accents with one colour per area (cyan research, amber ideas, violet agents,
magenta chat, lime capture), chamfered panels and monospace HUD labels.
Tokens live in `macos/Sources/SecondBrain/Support/Theme.swift` and
`android/app/src/main/java/com/secondbrain/android/ui/Theme.kt`.

## Hardware notes

**Dell Latitude 3440 (server):** 13th-gen Intel, no discrete GPU, so the AI
runs on the CPU. Expect roughly 5–10 tokens/second from `qwen3:4b-instruct`,
which is fine for scheduled agents and a few seconds slower than the Mac for
chat. The installer sets `BRAIN_NUM_CTX=4096` on GPU-less machines to keep
prompts fast. With 16 GB of RAM you can try a 7–8B instruct model for better
writing; with 8 GB, stay at 4B.

**M1, 8 GB (development Mac):** `qwen3:4b-instruct` answers in a few seconds.
Avoid reasoning ("thinking") models such as plain `qwen3:4b` for agents: one
took about 2.5 minutes to say hello. On 16 GB+, try a 7–8B instruct model:
set `BRAIN_CHAT_MODEL=…` on the server, or Settings → Chat model on the Mac.
