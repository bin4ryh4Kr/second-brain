import SwiftUI

/// ⌘K palette: one box for navigation, actions, agents and note search.
struct CommandPalette: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    @Binding var showCapture: Bool

    @State private var query = ""
    @State private var hits: [Hit] = []
    @State private var selected = 0
    @State private var searchTask: Task<Void, Never>?
    @FocusState private var focused: Bool

    struct Item: Identifiable {
        let id: String
        let icon: String
        let color: Color
        let title: String
        let detail: String
        let kind: String // GO, RUN, NOTE, DO
        let action: () -> Void
    }

    private var items: [Item] {
        let q = query.lowercased().trimmingCharacters(in: .whitespaces)
        var out: [Item] = []
        let commands: [Item] = [
            Item(id: "capture", icon: "plus", color: Neon.lime, title: "Quick capture", detail: "Save a thought to inbox", kind: "DO") {
                dismiss(); DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) { showCapture = true }
            },
            Item(id: "newchat", icon: "bubble.left.fill", color: Neon.magenta, title: "New chat", detail: "Ask your brain", kind: "DO") {
                state.chat = []; state.section = .chat; dismiss()
            },
        ] + NavSection.allCases.map { s in
            Item(id: "go-\(s.rawValue)", icon: s.icon, color: s.accent, title: "Go to \(s.rawValue)", detail: s.shortcut, kind: "GO") {
                state.section = s; dismiss()
            }
        } + state.agents.map { a in
            Item(id: "run-\(a.path)", icon: "play.fill", color: Neon.violet, title: "Run \(a.name)",
                 detail: a.running ? "running…" : a.queued == true ? "queued…" : "last \(relative(a.lastRun))", kind: "RUN") {
                state.perform { try await state.api.runAgent(a.path) }; dismiss()
            }
        }
        out += q.isEmpty ? commands : commands.filter { $0.title.lowercased().contains(q) }
        let notes: [(String, String, String)] = q.isEmpty
            ? (state.dashboard?.recent ?? []).prefix(6).map { ($0.path, $0.title, $0.date.relative) }
            : hits.map { ($0.path, $0.title, $0.snippet.replacingOccurrences(of: "**", with: "")) }
        out += notes.map { n in
            let folder = n.0.contains("/") ? String(n.0.split(separator: "/")[0]) : ""
            return Item(id: "note-\(n.0)", icon: "doc.text", color: Neon.accent(for: folder), title: n.1, detail: n.2, kind: "NOTE") {
                state.open(n.0); dismiss()
            }
        }
        return out
    }

    var body: some View {
        let list = items
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Image(systemName: "chevron.right").font(Neon.mono(14, .bold)).foregroundStyle(Neon.cyan).glow(Neon.cyan, radius: 3)
                TextField("Search notes, jump anywhere, run an agent…", text: $query)
                    .textFieldStyle(.plain)
                    .font(.system(size: 17))
                    .foregroundStyle(Neon.text)
                    .focused($focused)
                    .onSubmit { run(list) }
                    .onKeyPress(.downArrow) { selected = min(selected + 1, max(list.count - 1, 0)); return .handled }
                    .onKeyPress(.upArrow) { selected = max(selected - 1, 0); return .handled }
                    .onKeyPress(.escape) { dismiss(); return .handled }
                if searchTask != nil { ProgressView().controlSize(.small) }
            }
            .padding(16)
            Rectangle().fill(LinearGradient(colors: [Neon.cyan.opacity(0.6), Neon.magenta.opacity(0.4), .clear], startPoint: .leading, endPoint: .trailing)).frame(height: 1)

            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(spacing: 2) {
                        ForEach(Array(list.enumerated()), id: \.element.id) { i, item in
                            row(item, selected: i == selected).id(i)
                                .onTapGesture { selected = i; run(list) }
                                .onHover { if $0 { selected = i } }
                        }
                        if list.isEmpty {
                            Text("No matches").font(Neon.mono(12)).foregroundStyle(Neon.dim).padding(30)
                        }
                    }
                    .padding(8)
                }
                .onChange(of: selected) { proxy.scrollTo(selected, anchor: .center) }
            }
            .frame(height: 380)

            HStack(spacing: 14) {
                hint("↑↓", "move"); hint("↩", "open"); hint("esc", "close")
                Spacer()
                Text(query.isEmpty ? "recent notes" : "\(hits.count) note matches").font(Neon.mono(10)).foregroundStyle(Neon.faint)
            }
            .padding(.horizontal, 16).padding(.vertical, 10)
            .background(Neon.void.opacity(0.6))
        }
        .frame(width: 640)
        .background(Neon.panel)
        .preferredColorScheme(.dark)
        .onAppear { focused = true }
        .onChange(of: query) { selected = 0; search() }
    }

    private func row(_ item: Item, selected: Bool) -> some View {
        HStack(spacing: 12) {
            IconTile(icon: item.icon, color: item.color, size: 26)
            VStack(alignment: .leading, spacing: 2) {
                Text(item.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(Neon.text).lineLimit(1)
                Text(item.detail).font(Neon.mono(10)).foregroundStyle(Neon.dim).lineLimit(1)
            }
            Spacer()
            Text(item.kind).font(Neon.mono(9, .bold)).tracking(1).foregroundStyle(item.color.opacity(0.8))
                .padding(.horizontal, 6).padding(.vertical, 2)
                .overlay(Chamfer(cut: 3).strokeBorder(item.color.opacity(0.4)))
        }
        .padding(.horizontal, 10).padding(.vertical, 8)
        .background(Chamfer(cut: 7).fill(selected ? item.color.opacity(0.14) : .clear))
        .overlay(alignment: .leading) {
            if selected { Rectangle().fill(item.color).frame(width: 2).padding(.vertical, 6).glow(item.color, radius: 3) }
        }
        .contentShape(Rectangle())
    }

    private func hint(_ key: String, _ label: String) -> some View {
        HStack(spacing: 4) {
            Text(key).font(Neon.mono(10, .bold)).foregroundStyle(Neon.text)
                .padding(.horizontal, 5).padding(.vertical, 1)
                .overlay(RoundedRectangle(cornerRadius: 3).stroke(Neon.line))
            Text(label).font(Neon.mono(10)).foregroundStyle(Neon.dim)
        }
    }

    private func run(_ list: [Item]) {
        guard list.indices.contains(selected) else { return }
        list[selected].action()
    }

    /// Debounced so typing doesn't fire a search per keystroke.
    private func search() {
        searchTask?.cancel()
        let q = query.trimmingCharacters(in: .whitespaces)
        guard q.count >= 2 else { hits = []; searchTask = nil; return }
        searchTask = Task {
            try? await Task.sleep(for: .milliseconds(220))
            guard !Task.isCancelled else { return }
            let result = (try? await state.api.search(q)) ?? []
            guard !Task.isCancelled else { return }
            hits = Array(result.prefix(12))
            searchTask = nil
        }
    }
}
