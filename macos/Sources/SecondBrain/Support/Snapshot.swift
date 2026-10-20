import AppKit
import SwiftUI

/// Developer tool: `BRAIN_SNAPSHOT_DIR=/tmp/shots BRAIN_SNAPSHOT_URL=http://127.0.0.1:7790 SecondBrain`
/// renders each main screen offscreen to PNG and quits. Renders the app's own
/// views only; nothing on the user's screen is captured.
@MainActor
enum Snapshot {
    static func runIfRequested() -> Bool {
        let env = ProcessInfo.processInfo.environment
        guard let dir = env["BRAIN_SNAPSHOT_DIR"], let base = env["BRAIN_SNAPSHOT_URL"].flatMap(URL.init(string:)) else { return false }
        Task { await shoot(dir: URL(fileURLWithPath: dir), base: base) }
        return true
    }

    private static func shoot(dir: URL, base: URL) async {
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let state = AppState()
        state.overrideBase = base
        state.overrideToken = ProcessInfo.processInfo.environment["BRAIN_SNAPSHOT_TOKEN"] ?? ""
        state.connected = true
        await state.refresh() // also applies the server's theme
        state.chat = [
            ChatMessage(role: "user", content: "What did Oracle find this week?"),
            ChatMessage(role: "assistant", content: "## This week\n- **DeepSeek v4.1 Flash** shipped — see [[DeepSeek-v4.1-Flash-1017]].\n- Muse suggested a creator content kit.\n\n> Most actionable: test the new model for lead-gen copy.",
                        sources: [Source(path: "feed/2026-10-17 DeepSeek-v4.1-Flash-1017.md", title: "DeepSeek-v4.1-Flash-1017")]),
        ]
        let shots: [(String, NavSection, String?)] = [
            ("1-dashboard", .dashboard, nil), ("1b-inbox", .inbox, nil), ("2-chat", .chat, nil), ("3-notes", .feed, "feed/"),
            ("4-agents", .agents, nil), ("5-graph", .graph, nil),
        ]
        for (name, section, _) in shots {
            state.section = section
            let view = ContentView().environment(state).frame(width: 1320, height: 860)
            let host = NSHostingView(rootView: view)
            let win = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: 1320, height: 860),
                               styleMask: [.titled, .fullSizeContentView], backing: .buffered, defer: false)
            win.appearance = NSAppearance(named: Neon.palette.dark ? .darkAqua : .aqua)
            win.contentView = host
            win.orderBack(nil)
            try? await Task.sleep(for: .seconds(section == .graph ? 6 : 3))
            if section == .notes || section == .feed { try? await Task.sleep(for: .seconds(1)) }
            host.layoutSubtreeIfNeeded()
            if let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds) {
                host.cacheDisplay(in: host.bounds, to: rep)
                try? rep.representation(using: .png, properties: [:])?.write(to: dir.appendingPathComponent(name + ".png"))
            }
            win.orderOut(nil)
        }
        exit(0)
    }
}
