import SwiftUI

struct DashboardView: View {
    @Environment(AppState.self) private var state
    @Binding var showCapture: Bool
    @Binding var showPalette: Bool

    var body: some View {
        ScrollView {
            if let d = state.dashboard {
                VStack(alignment: .leading, spacing: 18) {
                    hero(d)
                    stats(d.stats)
                    if !d.ai.ok { aiWarning(d.ai) }
                    HStack(alignment: .top, spacing: 16) {
                        VStack(spacing: 16) {
                            Panel(title: "Research feed", icon: "antenna.radiowaves.left.and.right", color: Neon.cyan,
                                  action: ("ALL →", { state.section = .feed })) {
                                NoteRows(notes: d.feed, color: Neon.cyan, empty: "No research yet. Set up and switch on Oracle in Agents.")
                            }
                            Panel(title: "Ideas", icon: "lightbulb.fill", color: Neon.amber, action: ("ALL →", { state.section = .ideas })) {
                                NoteRows(notes: d.ideas, color: Neon.amber, empty: "Muse writes ideas here once a day.")
                            }
                            if !d.reports.isEmpty {
                                Panel(title: "Reports", icon: "doc.text.magnifyingglass", color: Neon.magenta) {
                                    NoteRows(notes: d.reports, color: Neon.magenta, empty: "")
                                }
                            }
                        }
                        VStack(spacing: 16) {
                            Panel(title: "Agent activity", icon: "cpu", color: Neon.violet, action: ("AGENTS →", { state.section = .agents })) {
                                RunRows(runs: d.runs)
                            }
                            Panel(title: "Open tasks", icon: "checklist", color: Neon.amber) { TaskRows(tasks: d.tasks) }
                            Panel(title: "Inbox", icon: "tray.full.fill", color: Neon.lime) {
                                NoteRows(notes: d.inbox, color: Neon.lime, empty: "Captures from the menu bar, phone or terminal land here.")
                            }
                        }
                    }
                }
                .padding(28)
                .frame(maxWidth: 1280)
                .frame(maxWidth: .infinity)
            } else {
                BootScreen(connected: state.connected).frame(maxWidth: .infinity, minHeight: 500)
            }
        }
        .scrollContentBackground(.hidden)
        .navigationTitle("")
        .task {
            // Light polling as a fallback in case the event stream drops.
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(60))
                await state.refresh()
            }
        }
    }

    private func hero(_ d: Dashboard) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: 6) {
                    HUDLabel(text: d.greeting + " · " + Date.now.formatted(.dateTime.weekday(.wide).day().month(.wide)), color: Neon.cyan)
                    Text("COMMAND CENTER")
                        .font(Neon.display(38))
                        .tracking(2)
                        .foregroundStyle(LinearGradient(colors: [Neon.text, Neon.cyan], startPoint: .leading, endPoint: .trailing))
                        .glow(Neon.cyan, radius: 6)
                    Text("Capture, research and act — every agent shares one memory.")
                        .font(.system(size: 13)).foregroundStyle(Neon.dim)
                }
                Spacer()
                TimelineView(.periodic(from: .now, by: 1)) { ctx in
                    Text(ctx.date, format: Date.VerbatimFormatStyle(format: "\(hour: .twoDigits(clock: .twentyFourHour, hourCycle: .zeroBased)):\(minute: .twoDigits):\(second: .twoDigits)", timeZone: .current, calendar: .current))
                        .font(Neon.mono(26, .bold)).foregroundStyle(Neon.text.opacity(0.9)).monospacedDigit()
                }
            }
            HStack(spacing: 10) {
                Button { state.chat = []; state.section = .chat } label: { Label("New chat", systemImage: "bubble.left.fill") }
                    .buttonStyle(.neon(Neon.magenta))
                Button { showCapture = true } label: { Label("Capture", systemImage: "plus") }
                    .buttonStyle(.neon(Neon.lime))
                Button { state.section = .agents } label: { Label("Agents", systemImage: "cpu") }
                    .buttonStyle(.neon(Neon.violet))
                if let oracle = state.agents.first(where: { $0.kind == "research" && $0.enabled != false }) {
                    Button { state.perform { try await state.api.runAgent(oracle.path) } } label: {
                        Label(oracle.running ? "\(oracle.name) running…" : oracle.queued == true ? "\(oracle.name) queued…" : "Run \(oracle.name)", systemImage: "bolt.fill")
                    }
                    .buttonStyle(.neon(Neon.cyan))
                    .disabled(oracle.busy)
                }
                Spacer()
                Button { showPalette = true } label: { Label("⌘K", systemImage: "command") }
                    .buttonStyle(.neon(Neon.dim, filled: false))
            }
        }
        .neonPanel(Neon.cyan, cut: 18, padding: 22)
    }

    private func stats(_ s: Stats) -> some View {
        HStack(spacing: 12) {
            StatTile(value: s.notes, label: "Notes", sub: "+\(s.notesThisWeek) this week", color: Color(hex: 0x9AA8FF))
            StatTile(value: s.inbox, label: "Inbox", sub: "to process", color: Neon.lime)
            StatTile(value: s.feedToday, label: "Researched", sub: "today", color: Neon.cyan)
            StatTile(value: s.ideasThisWeek, label: "Idea sets", sub: "this week", color: Neon.amber)
            StatTile(value: s.embeddedChunks, label: "Memory", sub: s.pendingEmbeds > 0 ? "\(s.pendingEmbeds) indexing…" : "chunks indexed", color: Neon.magenta)
        }
    }

    private func aiWarning(_ ai: AIStatus) -> some View {
        HStack(alignment: .top, spacing: 12) {
            IconTile(icon: "exclamationmark.triangle.fill", color: Neon.amber, size: 30)
            VStack(alignment: .leading, spacing: 4) {
                Text("LOCAL AI OFFLINE").font(Neon.mono(12, .bold)).tracking(1.2).foregroundStyle(Neon.amber)
                Text(ai.error ?? "").font(.callout).foregroundStyle(Neon.text).textSelection(.enabled)
                Text("Start Ollama (open the Ollama app or run `ollama serve`). Search falls back to keywords until then.")
                    .font(Neon.mono(10)).foregroundStyle(Neon.dim)
            }
            Spacer()
        }
        .neonPanel(Neon.amber)
    }
}

struct BootScreen: View {
    var connected: Bool
    @State private var phase = 0.0
    var body: some View {
        VStack(spacing: 14) {
            ZStack {
                Circle().stroke(Neon.line, lineWidth: 2).frame(width: 64, height: 64)
                Circle().trim(from: 0, to: 0.25).stroke(Neon.cyan, style: StrokeStyle(lineWidth: 2, lineCap: .round))
                    .frame(width: 64, height: 64).rotationEffect(.degrees(phase)).glow(Neon.cyan, radius: 4)
                Image(systemName: "brain.head.profile").font(.system(size: 22)).foregroundStyle(Neon.cyan)
            }
            Text(connected ? "SYNCING MEMORY…" : "ESTABLISHING LINK…").font(Neon.mono(12, .bold)).tracking(2).foregroundStyle(Neon.dim)
        }
        .onAppear { withAnimation(.linear(duration: 1).repeatForever(autoreverses: false)) { phase = 360 } }
    }
}

struct StatTile: View {
    var value: Int
    var label: String
    var sub: String
    var color: Color
    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label.uppercased()).font(Neon.mono(10, .semibold)).tracking(1.2).foregroundStyle(Neon.dim)
            Text("\(value)").font(Neon.mono(30, .bold)).foregroundStyle(color).glow(color, radius: 4)
                .contentTransition(.numericText()).animation(.default, value: value)
            Text(sub).font(Neon.mono(10)).foregroundStyle(Neon.faint).lineLimit(1)
            // Thin bar echoing the value, for a HUD feel.
            GeometryReader { g in
                Rectangle().fill(color.opacity(0.15))
                    .overlay(alignment: .leading) {
                        Rectangle().fill(color).frame(width: g.size.width * min(1, CGFloat(value) / CGFloat(max(value, 20)))).glow(color, radius: 2)
                    }
            }
            .frame(height: 2)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .neonPanel(color, cut: 10, padding: 14)
    }
}

struct Panel<Content: View>: View {
    var title: String
    var icon: String
    var color: Color
    var action: (String, () -> Void)? = nil
    @ViewBuilder var content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                IconTile(icon: icon, color: color, size: 24)
                HUDLabel(text: title, color: Neon.text)
                Spacer()
                if let action {
                    Button(action.0, action: action.1).buttonStyle(.plain).font(Neon.mono(10, .bold)).foregroundStyle(color)
                }
            }
            content
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .neonPanel(color)
    }
}

struct NoteRows: View {
    @Environment(AppState.self) private var state
    var notes: [NoteSummary]
    var color: Color = Neon.cyan
    var empty: String
    var body: some View {
        if notes.isEmpty {
            Text(empty).font(Neon.mono(11)).foregroundStyle(Neon.faint)
        } else {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(notes) { n in HoverRow(color: color) { state.open(n.path) } content: {
                    Rectangle().fill(color).frame(width: 4, height: 4).glow(color, radius: 2)
                    Text(n.title).font(.system(size: 13)).foregroundStyle(Neon.text).lineLimit(1)
                    Spacer()
                    Text(n.date.relative).font(Neon.mono(10)).foregroundStyle(Neon.faint)
                } }
            }
        }
    }
}

/// A list row that lights up on hover.
struct HoverRow<Content: View>: View {
    var color: Color
    var action: () -> Void
    @ViewBuilder var content: Content
    @State private var hover = false
    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) { content }
                .padding(.horizontal, 8).padding(.vertical, 6)
                .background(Chamfer(cut: 5).fill(hover ? color.opacity(0.10) : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hover = $0 }
    }
}

struct TaskRows: View {
    @Environment(AppState.self) private var state
    var tasks: [BrainTask]
    @State private var done: Set<String> = []
    var body: some View {
        if tasks.isEmpty {
            Text("No open tasks. Write `- [ ] something` in any note.").font(Neon.mono(11)).foregroundStyle(Neon.faint)
        } else {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(tasks.prefix(12)) { t in
                    let isDone = done.contains(t.id)
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        Button {
                            withAnimation(.easeOut(duration: 0.2)) { _ = done.insert(t.id) }
                            state.perform { try await state.api.completeTask(t) }
                        } label: {
                            Image(systemName: isDone ? "checkmark.square.fill" : "square")
                                .foregroundStyle(isDone ? Neon.lime : Neon.amber)
                        }
                        .buttonStyle(.plain)
                        .help("Mark done")
                        VStack(alignment: .leading, spacing: 1) {
                            Text(t.display).font(.system(size: 13)).foregroundStyle(isDone ? Neon.faint : Neon.text).strikethrough(isDone)
                            Button(t.title) { state.open(t.path) }.buttonStyle(.plain).font(Neon.mono(10)).foregroundStyle(Neon.dim)
                        }
                    }
                }
            }
        }
    }
}

struct RunRows: View {
    var runs: [AgentRun]
    var body: some View {
        if runs.isEmpty {
            Text("No agent runs yet.").font(Neon.mono(11)).foregroundStyle(Neon.faint)
        } else {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(runs.prefix(6)) { r in
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        StatusDot(status: r.status)
                        VStack(alignment: .leading, spacing: 2) {
                            HStack {
                                Text(r.agentName.uppercased()).font(Neon.mono(11, .bold)).tracking(0.8).foregroundStyle(Neon.text)
                                Text(r.status.uppercased()).font(Neon.mono(9, .bold)).foregroundStyle(StatusDot.color(r.status))
                            }
                            Text(r.message.isEmpty ? "working…" : r.message).font(Neon.mono(10)).foregroundStyle(Neon.dim).lineLimit(2)
                        }
                        Spacer()
                        Text(relative(r.started)).font(Neon.mono(10)).foregroundStyle(Neon.faint)
                    }
                }
            }
        }
    }
}

struct StatusDot: View {
    var status: String
    static func color(_ s: String) -> Color { s == "ok" ? Neon.lime : s == "running" ? Neon.cyan : s == "queued" ? Neon.amber : Neon.red }
    var body: some View {
        Group {
            if status == "running" { Pulse(color: Neon.cyan) }
            else { Rectangle().fill(Self.color(status)).frame(width: 7, height: 7).rotationEffect(.degrees(45)).glow(Self.color(status), radius: 2) }
        }
        .frame(width: 14)
    }
}
