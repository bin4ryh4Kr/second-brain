#!/usr/bin/env bash
# Builds "Second Brain.app" with the Go brain server bundled inside.
#   ./build.sh            → build into macos/dist/
#   ./build.sh --install  → also copy to /Applications
set -euo pipefail
cd "$(dirname "$0")"
ROOT="$(cd .. && pwd)"
APP="dist/Second Brain.app"

# Without full Xcode, the macOS 27 SDK lacks SwiftUI's macro plugin, so fall
# back to the newest SDK that builds with the Command Line Tools alone.
if ! xcode-select -p | grep -q Xcode.app; then
  for sdk in /Library/Developer/CommandLineTools/SDKs/MacOSX26.sdk /Library/Developer/CommandLineTools/SDKs/MacOSX15.sdk; do
    if [ -d "$sdk" ]; then export SDKROOT="$sdk"; break; fi
  done
fi

echo "› building brain server"
(cd "$ROOT/server" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o brain ./cmd/brain)

echo "› building macOS app${SDKROOT:+ (SDK: $(basename "$SDKROOT"))}"
swift build -c release --arch arm64

echo "› assembling bundle"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp .build/release/SecondBrain "$APP/Contents/MacOS/SecondBrain"
cp Resources/Info.plist "$APP/Contents/Info.plist"
cp "$ROOT/server/brain" "$APP/Contents/Resources/brain"
[ -f Resources/AppIcon.icns ] || ./make-icon.sh >/dev/null 2>&1 || true
[ -f Resources/AppIcon.icns ] && cp Resources/AppIcon.icns "$APP/Contents/Resources/"

echo "› signing (ad-hoc)"
codesign --force --sign - "$APP/Contents/Resources/brain"
codesign --force --sign - --options runtime --entitlements Resources/SecondBrain.entitlements "$APP"

if [ "${1:-}" = "--install" ]; then
  rm -rf "/Applications/Second Brain.app"
  cp -R "$APP" /Applications/
  echo "✓ installed to /Applications/Second Brain.app"
else
  echo "✓ built $APP"
fi
