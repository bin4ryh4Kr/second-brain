#!/usr/bin/env bash
# Renders a simple app icon (brain symbol on a purple gradient) to Resources/AppIcon.icns.
set -euo pipefail
cd "$(dirname "$0")"
TMP="$(mktemp -d)"
cat > "$TMP/icon.swift" <<'EOF'
import AppKit
let size = 1024.0
let img = NSImage(size: NSSize(width: size, height: size))
img.lockFocus()
let rect = NSRect(x: 0, y: 0, width: size, height: size).insetBy(dx: 80, dy: 80)
let path = NSBezierPath(roundedRect: rect, xRadius: 190, yRadius: 190)
NSGradient(starting: NSColor(red: 0.45, green: 0.30, blue: 0.95, alpha: 1),
           ending: NSColor(red: 0.20, green: 0.10, blue: 0.55, alpha: 1))!.draw(in: path, angle: -90)
let cfg = NSImage.SymbolConfiguration(pointSize: 520, weight: .regular).applying(.init(paletteColors: [.white]))
if let sym = NSImage(systemSymbolName: "brain.head.profile", accessibilityDescription: nil)?.withSymbolConfiguration(cfg) {
    let s = sym.size
    sym.draw(in: NSRect(x: (size - s.width) / 2, y: (size - s.height) / 2, width: s.width, height: s.height))
}
img.unlockFocus()
let rep = NSBitmapImageRep(data: img.tiffRepresentation!)!
try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
EOF
swiftc -o "$TMP/icon" "$TMP/icon.swift" 2>/dev/null || SDKROOT=/Library/Developer/CommandLineTools/SDKs/MacOSX26.sdk swiftc -o "$TMP/icon" "$TMP/icon.swift"
"$TMP/icon" "$TMP/icon.png"
mkdir -p "$TMP/AppIcon.iconset"
for s in 16 32 128 256 512; do
  sips -z $s $s "$TMP/icon.png" --out "$TMP/AppIcon.iconset/icon_${s}x${s}.png" >/dev/null
  sips -z $((s*2)) $((s*2)) "$TMP/icon.png" --out "$TMP/AppIcon.iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$TMP/AppIcon.iconset" -o Resources/AppIcon.icns
rm -rf "$TMP"
echo "✓ Resources/AppIcon.icns"
