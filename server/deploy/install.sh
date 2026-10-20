#!/usr/bin/env bash
# Installs the Second Brain server on Ubuntu as a systemd service.
#   sudo ./install.sh                         install or upgrade
#   sudo ./install.sh --laptop --with-ollama  e.g. a Dell Latitude used as a server
#     --laptop           keep running with the lid closed; never suspend
#     --with-ollama      install Ollama, tune it for CPU-only inference, pull the models
#     --with-vision      pull a vision model so photos get described (~3.3 GB)
#     --with-whisper     build whisper.cpp + ffmpeg so voice memos get transcribed
#     --whisper-model=M  tiny | base (default, 148 MB) | small (488 MB) | medium (1.5 GB)
#     --with-https       make a private certificate for this server's names/IPs and serve
#                        HTTPS on port 7443 too (the web app needs it for notifications,
#                        voice memos and installing to the home screen)
#     --https-names=a,b  names/IPs for the certificate (default: detected, incl. NetBird/Tailscale)
#     --agent-model=M    also pull a small model for background work (e.g. qwen3:1.7b)
# Re-running keeps your existing /etc/brain/brain.env (and token) and vault.
set -euo pipefail
cd "$(dirname "$0")"

[ "$(id -u)" = 0 ] || { echo "run with sudo"; exit 1; }

LAPTOP=0; WITH_OLLAMA=0; WITH_VISION=0; WITH_WHISPER=0; WHISPER_MODEL=base
WITH_HTTPS=0; HTTPS_NAMES=""; AGENT_MODEL=""
VISION_MODEL=qwen3-vl:4b
WHISPER_VERSION=1.9.5
for arg in "$@"; do
  case "$arg" in
    --laptop) LAPTOP=1 ;;
    --with-ollama) WITH_OLLAMA=1 ;;
    --with-vision) WITH_VISION=1 ;;
    --with-whisper) WITH_WHISPER=1 ;;
    --whisper-model=*) WITH_WHISPER=1; WHISPER_MODEL="${arg#*=}" ;;
    --with-https) WITH_HTTPS=1 ;;
    --https-names=*) WITH_HTTPS=1; HTTPS_NAMES="${arg#*=}" ;;
    --agent-model=*) AGENT_MODEL="${arg#*=}" ;;
    *) echo "unknown option $arg"; exit 1 ;;
  esac
done

# SHA-256 of the whisper.cpp models, as published on Hugging Face.
case "$WHISPER_MODEL" in
  tiny)   WHISPER_SHA=be07e048e1e599ad46341c8d2a135645097a538221678b7acdd1b1919c6e1b21 ;;
  base)   WHISPER_SHA=60ed5bc3dd14eea856493d334349b405782ddcaf0028d4b5df4088345fba2efe ;;
  small)  WHISPER_SHA=1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b ;;
  medium) WHISPER_SHA=6c14d5adee5f86394037b4e4e8b59f1673b6cee10e3cf0b11bbdbee79c156208 ;;
  *) echo "unknown whisper model $WHISPER_MODEL (tiny, base, small, medium)"; exit 1 ;;
esac

# set_env KEY VALUE: set a setting in brain.env, keeping everything else.
set_env() {
  if grep -q "^$1=" /etc/brain/brain.env; then
    sed -i "s|^$1=.*|$1=$2|" /etc/brain/brain.env
  else
    echo "$1=$2" >> /etc/brain/brain.env
  fi
}

case "$(uname -m)" in
  x86_64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo "unsupported architecture $(uname -m)"; exit 1 ;;
esac
BIN="brain-linux-$ARCH"
[ -f "$BIN" ] || { echo "missing $BIN next to this script"; exit 1; }

# git keeps the nightly backups; poppler-utils reads PDFs. A broken
# third-party PPA makes apt-get update fail even though Ubuntu's own
# repositories are fine, so warn and carry on.
echo "› installing git and poppler-utils"
apt-get update -qq || echo "! apt-get update reported errors (often an outdated PPA in /etc/apt/sources.list.d); continuing"
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq git poppler-utils ca-certificates curl >/dev/null

echo "› installing /usr/local/bin/brain"
install -m 0755 "$BIN" /usr/local/bin/brain

if ! id brain >/dev/null 2>&1; then
  echo "› creating system user 'brain'"
  useradd --system --home /srv/brain --shell /usr/sbin/nologin brain
fi
mkdir -p /srv/brain/vault
chown -R brain:brain /srv/brain

mkdir -p /etc/brain
if [ ! -f /etc/brain/brain.env ]; then
  echo "› writing /etc/brain/brain.env with a new API token"
  TOKEN="$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')"
  cat > /etc/brain/brain.env <<EOF
# Second Brain server settings. After editing: sudo systemctl restart brain
BRAIN_VAULT=/srv/brain/vault
# 0.0.0.0 listens on every interface (the token is required). To limit it to
# Tailscale, use your tailnet IP instead, e.g. 100.101.102.103:7777
BRAIN_ADDR=0.0.0.0:7777
BRAIN_TOKEN=$TOKEN
# Ollama: local, or point at a stronger machine (e.g. your Mac over Tailscale).
OLLAMA_URL=http://127.0.0.1:11434
BRAIN_CHAT_MODEL=qwen3:4b-instruct
# Model that looks at photos; empty = the chat model, if it can see. Models
# chosen in the apps (saved in /srv/brain/vault/.brain/settings.json) win.
BRAIN_VISION_MODEL=
# Changing the embedding model re-embeds every note once.
BRAIN_EMBED_MODEL=nomic-embed-text
# Context window. 4096 roughly halves prompt processing time on CPU-only
# machines; raise to 8192 if answers miss context.
BRAIN_NUM_CTX=$( [ -e /dev/nvidia0 ] && echo 8192 || echo 4096 )
EOF
  chmod 600 /etc/brain/brain.env
  chown root:root /etc/brain/brain.env
fi

if [ "$LAPTOP" = 1 ]; then
  echo "› laptop mode: ignore the lid, never suspend"
  mkdir -p /etc/systemd/logind.conf.d
  cat > /etc/systemd/logind.conf.d/50-brain-server.conf <<'EOF'
# Installed by Second Brain (install.sh --laptop): run as a server with the lid closed.
[Login]
HandleLidSwitch=ignore
HandleLidSwitchExternalPower=ignore
HandleLidSwitchDocked=ignore
EOF
  systemctl mask --quiet sleep.target suspend.target hibernate.target hybrid-sleep.target
  # Reloading logind now can end a logged-in desktop session, so leave it for the next boot.
  echo "  (lid setting applies after a reboot, or now with: sudo systemctl restart systemd-logind)"
fi

if [ "$WITH_OLLAMA" = 1 ]; then
  if ! command -v ollama >/dev/null 2>&1; then
    echo "› installing Ollama (from ollama.com)"
    curl -fsSL https://ollama.com/install.sh | sh
  fi
  echo "› tuning Ollama for CPU inference"
  mkdir -p /etc/systemd/system/ollama.service.d
  cat > /etc/systemd/system/ollama.service.d/50-brain.conf <<'EOF'
# Installed by Second Brain: one request at a time (agents queue anyway) and
# keep the chat + embedding models resident so replies start fast.
[Service]
Environment=OLLAMA_NUM_PARALLEL=1
Environment=OLLAMA_MAX_LOADED_MODELS=2
Environment=OLLAMA_KEEP_ALIVE=30m
EOF
  systemctl daemon-reload
  systemctl restart ollama
  for i in $(seq 1 20); do curl -s http://127.0.0.1:11434/api/tags >/dev/null && break; sleep 1; done
  CHAT_MODEL=$(grep -Po '(?<=^BRAIN_CHAT_MODEL=).*' /etc/brain/brain.env || echo qwen3:4b-instruct)
  EMBED_MODEL=$(grep -Po '(?<=^BRAIN_EMBED_MODEL=).*' /etc/brain/brain.env || echo nomic-embed-text)
  echo "› pulling $CHAT_MODEL and $EMBED_MODEL (about 2.8 GB)"
  ollama pull "$CHAT_MODEL"
  ollama pull "$EMBED_MODEL"
fi

if [ "$WITH_VISION" = 1 ]; then
  if ! command -v ollama >/dev/null 2>&1; then
    echo "! --with-vision needs Ollama on this machine (add --with-ollama), skipping"
  else
    echo "› pulling vision model $VISION_MODEL (about 3.3 GB)"
    ollama pull "$VISION_MODEL"
    grep -q '^BRAIN_VISION_MODEL=.' /etc/brain/brain.env || set_env BRAIN_VISION_MODEL "$VISION_MODEL"
  fi
fi

if [ "$WITH_WHISPER" = 1 ]; then
  echo "› installing ffmpeg and build tools"
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ffmpeg build-essential cmake >/dev/null
  if [ "$(whisper-cli --version 2>&1 | grep -o '[0-9]*\.[0-9]*\.[0-9]*' | head -1)" != "$WHISPER_VERSION" ]; then
    echo "› building whisper.cpp $WHISPER_VERSION (a few minutes)"
    SRC=$(mktemp -d)
    git clone -q --depth 1 --branch "v$WHISPER_VERSION" https://github.com/ggml-org/whisper.cpp "$SRC"
    # Static build: one self-contained binary, tuned for this CPU.
    cmake -S "$SRC" -B "$SRC/build" -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF \
      -DWHISPER_BUILD_TESTS=OFF -DWHISPER_SDL2=OFF >/dev/null
    cmake --build "$SRC/build" -j "$(nproc)" --target whisper-cli >/dev/null
    install -m 0755 "$SRC/build/bin/whisper-cli" /usr/local/bin/whisper-cli
    rm -rf "$SRC"
  fi
  MODEL_FILE=/srv/brain/models/ggml-$WHISPER_MODEL.bin
  mkdir -p /srv/brain/models
  if ! echo "$WHISPER_SHA  $MODEL_FILE" | sha256sum -c --status 2>/dev/null; then
    echo "› downloading whisper model $WHISPER_MODEL"
    curl -fL --retry 3 -o "$MODEL_FILE.part" "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-$WHISPER_MODEL.bin"
    echo "$WHISPER_SHA  $MODEL_FILE.part" | sha256sum -c --status || { rm -f "$MODEL_FILE.part"; echo "✗ model checksum mismatch"; exit 1; }
    mv "$MODEL_FILE.part" "$MODEL_FILE"
  fi
  chown -R brain:brain /srv/brain/models
  set_env BRAIN_WHISPER /usr/local/bin/whisper-cli
  set_env BRAIN_WHISPER_MODEL "$MODEL_FILE"
  grep -q '^BRAIN_WHISPER_LANG=' /etc/brain/brain.env || set_env BRAIN_WHISPER_LANG auto
fi

if [ -n "$AGENT_MODEL" ]; then
  if command -v ollama >/dev/null 2>&1; then
    echo "› pulling $AGENT_MODEL for background work (pick it in Settings → AI models)"
    ollama pull "$AGENT_MODEL"
  else
    echo "! --agent-model needs Ollama on this machine, skipping"
  fi
fi

if [ "$WITH_HTTPS" = 1 ]; then
  if [ -z "$HTTPS_NAMES" ]; then
    # Every name and address a device might use: host names, all IPs
    # (NetBird/Tailscale included) and the mesh VPN's DNS name.
    HTTPS_NAMES="$(hostname),$(hostname -f 2>/dev/null || true),localhost,127.0.0.1,$(hostname -I | tr ' ' ',')"
    NB=$(netbird status 2>/dev/null | awk '/^FQDN:/{print $2}' || true)
    TS=$(tailscale status --json 2>/dev/null | grep -Po '"DNSName":\s*"\K[^"]+' | head -1 | sed 's/\.$//' || true)
    HTTPS_NAMES="$HTTPS_NAMES,$NB,$TS"
  fi
  NAMES=$(echo "$HTTPS_NAMES" | tr ',' '\n' | sed '/^$/d' | sort -u | tr '\n' ' ')
  echo "› making the HTTPS certificate for: $NAMES"
  # shellcheck disable=SC2086
  /usr/local/bin/brain tls --dir /etc/brain/tls $NAMES
  chown root:brain /etc/brain/tls /etc/brain/tls/server.key
  chmod 0750 /etc/brain/tls; chmod 0640 /etc/brain/tls/server.key; chmod 0600 /etc/brain/tls/ca.key
  set_env BRAIN_TLS_DIR /etc/brain/tls
  grep -q '^BRAIN_TLS_ADDR=' /etc/brain/brain.env || set_env BRAIN_TLS_ADDR 0.0.0.0:7443
fi

install -m 0644 brain.service /etc/systemd/system/brain.service
systemctl daemon-reload
systemctl enable --now brain
systemctl restart brain

# Let the terminal app find the server without flags.
cat > /etc/profile.d/brain.sh <<'EOF'
export BRAIN_SERVER=http://127.0.0.1:7777
EOF

sleep 2
echo
if systemctl is-active --quiet brain; then
  echo "✓ brain server is running"
else
  echo "✗ brain server failed to start — see: journalctl -u brain -n 50"
fi
if ! grep -q '^BRAIN_WHISPER_MODEL=.' /etc/brain/brain.env; then
  echo
  echo "· Voice memos are saved but not transcribed. Re-run with --with-whisper to turn that on."
fi
if ! command -v ollama >/dev/null 2>&1 && grep -q '^OLLAMA_URL=http://127.0.0.1' /etc/brain/brain.env; then
  echo
  echo "! Ollama isn't installed here. Re-run with --with-ollama, or set OLLAMA_URL"
  echo "  in /etc/brain/brain.env to another machine's Ollama."
fi
IP=$(hostname -I | tr ' ' '\n' | grep -m1 '^100\.' || hostname -I | awk '{print $1}')
echo
echo "Web app:  http://$IP:7777   (open it on any device; paste the API token)"
if grep -q '^BRAIN_TLS_DIR=.' /etc/brain/brain.env; then
  echo "          https://$IP:7443  after installing the certificate from http://$IP:7777/ca.crt"
  echo "          (mesh VPN: allow TCP 7443 as well as 7777 in its access policy)"
fi
echo
echo "API token (paste into the web app or Mac/Android app → Settings):"
echo "  sudo grep BRAIN_TOKEN /etc/brain/brain.env"
echo
echo "Terminal app:  BRAIN_TOKEN=\$(sudo grep -Po '(?<=BRAIN_TOKEN=).*' /etc/brain/brain.env) brain tui"
