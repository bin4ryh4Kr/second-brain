import SwiftUI

extension NavSection {
    var accent: Color {
        switch self {
        case .dashboard: Neon.cyan
        case .inbox: Neon.lime
        case .chat: Neon.magenta
        case .notes: Color(hex: 0x9AA8FF)
        case .feed: Neon.cyan
        case .ideas: Neon.amber
        case .agents: Neon.violet
        case .graph: Neon.lime
        }
    }
    var shortcut: String { "⌘\((NavSection.allCases.firstIndex(of: self) ?? 0) + 1)" }
}

struct ContentView: View {
    @Environment(AppState.self) private var state
    @State private var showCapture = false
    @State private var showPalette = false

    var body: some View {
        NavigationSplitView {
            Sidebar(showPalette: $showPalette, showCapture: $showCapture)
                .navigationSplitViewColumnWidth(min: 240, ideal: 260, max: 320)
        } detail: {
            ZStack {
                GridBackdrop()
                Group {
                    switch state.section ?? .dashboard {
                    case .dashboard: DashboardView(showCapture: $showCapture, showPalette: $showPalette)
                    case .inbox: InboxView()
                    case .chat: ChatView()
                    case .notes: NotesView(prefix: "", title: "Notes")
                    case .feed: NotesView(prefix: "feed/", title: "Research Feed")
                    case .ideas: NotesView(prefix: "ideas/", title: "Ideas")
                    case .agents: AgentsView()
                    case .graph: GraphView()
                    }
                }
            }
            .toolbar {
                ToolbarItemGroup(placement: .primaryAction) {
                    Button { showPalette = true } label: { Label("Command palette", systemImage: "command") }
                        .help("Search & commands (⌘K)")
                    Button { showCapture = true } label: { Label("Capture", systemImage: "plus.square.dashed") }
                        .help("Quick capture (⇧⌘K)")
                }
            }
        }
        .id(state.themeID) // a new theme redraws everything with its colours
        .preferredColorScheme(Neon.palette.dark ? .dark : .light)
        .tint(Neon.cyan)
        .sheet(isPresented: $showCapture) { CaptureSheet() }
        .sheet(isPresented: $showPalette) { CommandPalette(showCapture: $showCapture) }
        .onReceive(NotificationCenter.default.publisher(for: .quickCapture)) { _ in showCapture = true }
        .onReceive(NotificationCenter.default.publisher(for: .commandPalette)) { _ in showPalette = true }
        .overlay(alignment: .bottom) {
            if let err = state.lastError {
                ErrorBanner(message: err) { state.lastError = nil }.padding()
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(.easeOut(duration: 0.2), value: state.lastError)
    }
}

// MARK: - Sidebar

struct Sidebar: View {
    @Environment(AppState.self) private var state
    @Binding var showPalette: Bool
    @Binding var showCapture: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            counters.padding(.horizontal, 14).padding(.bottom, 12)
            searchTrigger.padding(.horizontal, 14).padding(.bottom, 14)
            HUDLabel(text: "Navigation", color: Neon.faint).padding(.horizontal, 16).padding(.bottom, 6)
            ScrollView {
                VStack(spacing: 2) {
                    ForEach(NavSection.allCases) { s in NavRow(section: s, subtitle: subtitle(s)) }
                }
                .padding(.horizontal, 8)
            }
            Spacer(minLength: 0)
            ConnectionBadge().padding(14)
        }
        .background(
            LinearGradient(colors: [Neon.panel, Neon.void], startPoint: .top, endPoint: .bottom)
                .overlay(alignment: .trailing) { Rectangle().fill(Neon.line).frame(width: 1) }
                .ignoresSafeArea()
        )
    }

    private var header: some View {
        HStack(spacing: 10) {
            ZStack {
                Chamfer(cut: 8).fill(Neon.cyan.opacity(0.12))
                Chamfer(cut: 8).strokeBorder(Neon.cyan.opacity(0.7), lineWidth: 1)
                Image(systemName: "brain.head.profile").font(.system(size: 16, weight: .semibold)).foregroundStyle(Neon.cyan)
            }
            .frame(width: 34, height: 34)
            .glow(Neon.cyan, radius: 4)
            VStack(alignment: .leading, spacing: 1) {
                Text("SECOND//BRAIN").font(Neon.mono(13, .heavy)).foregroundStyle(Neon.text).tracking(0.5)
                    .lineLimit(1).minimumScaleFactor(0.7)
                Text("command center").font(Neon.mono(10)).foregroundStyle(Neon.dim)
            }
            Spacer()
            Button { state.section = .chat } label: { Image(systemName: "bubble.left.fill") }
                .buttonStyle(SquareIconButton(color: Neon.magenta)).help("New chat")
            Button { showCapture = true } label: { Image(systemName: "plus") }
                .buttonStyle(SquareIconButton(color: Neon.lime)).help("Capture")
        }
        .padding(.horizontal, 14).padding(.top, 14).padding(.bottom, 14)
    }

    private var counters: some View {
        let s = state.dashboard?.stats
        let running = state.agents.filter(\.running).count
        return HStack(spacing: 0) {
            Counter(value: s?.notes ?? 0, label: "Notes", color: Color(hex: 0x9AA8FF))
            Counter(value: state.dashboard?.tasks.count ?? 0, label: "Tasks", color: Neon.amber)
            Counter(value: state.agents.count, label: "Agents", color: Neon.violet)
            Counter(value: running, label: "Live", color: running > 0 ? Neon.lime : Neon.faint)
        }
        .padding(.vertical, 10)
        .background(Chamfer(cut: 8).fill(Neon.void.opacity(0.6)))
        .overlay(Chamfer(cut: 8).strokeBorder(Neon.line, lineWidth: 1))
    }

    private var searchTrigger: some View {
        Button { showPalette = true } label: {
            HStack {
                Image(systemName: "magnifyingglass")
                Text("Search or run a command…")
                Spacer()
                Text("⌘K").font(Neon.mono(10, .bold)).padding(.horizontal, 5).padding(.vertical, 2)
                    .overlay(RoundedRectangle(cornerRadius: 3).stroke(Neon.line))
            }
            .font(.system(size: 12))
            .foregroundStyle(Neon.dim)
            .padding(.horizontal, 10).padding(.vertical, 8)
            .background(Chamfer(cut: 6).fill(Neon.void.opacity(0.7)))
            .overlay(Chamfer(cut: 6).strokeBorder(Neon.line, lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func subtitle(_ s: NavSection) -> String {
        let d = state.dashboard
        switch s {
        case .dashboard: return d.map { "\($0.stats.notesThisWeek) notes this week" } ?? "overview & activity"
        case .inbox: return state.inboxCount == 0 ? "all sorted" : "\(state.inboxCount) to sort"
        case .chat: return state.chat.isEmpty ? "ask your brain" : "\(state.chat.count / 2) exchange(s)"
        case .notes: return "\(d?.stats.notes ?? 0) notes · \(d?.stats.inbox ?? 0) in inbox"
        case .feed: return "\(d?.stats.feedToday ?? 0) researched today"
        case .ideas: return "\(d?.stats.ideasThisWeek ?? 0) idea sets this week"
        case .agents:
            let running = state.agents.filter(\.running).count
            return running > 0 ? "\(running) running now" : "\(state.agents.filter { $0.enabled != false }.count) active"
        case .graph: return "linked knowledge"
        }
    }
}

struct Counter: View {
    var value: Int
    var label: String
    var color: Color
    var body: some View {
        VStack(spacing: 2) {
            Text("\(value)").font(Neon.mono(17, .bold)).foregroundStyle(color).glow(color, radius: 2)
                .contentTransition(.numericText()).animation(.default, value: value)
            Text(label.uppercased()).font(Neon.mono(8.5, .semibold)).tracking(0.8).foregroundStyle(Neon.dim)
        }
        .frame(maxWidth: .infinity)
    }
}

struct NavRow: View {
    @Environment(AppState.self) private var state
    var section: NavSection
    var subtitle: String
    @State private var hover = false

    var body: some View {
        let selected = (state.section ?? .dashboard) == section
        Button { state.section = section } label: {
            HStack(spacing: 11) {
                IconTile(icon: section.icon, color: section.accent, size: 30)
                    .opacity(selected || hover ? 1 : 0.85)
                VStack(alignment: .leading, spacing: 1) {
                    Text(section.rawValue).font(.system(size: 13, weight: .semibold)).foregroundStyle(Neon.text)
                    Text(subtitle).font(Neon.mono(10)).foregroundStyle(Neon.dim).lineLimit(1)
                }
                Spacer()
                if section == .agents && state.agents.contains(where: \.running) { Pulse(color: Neon.lime) }
                else if hover { Text(section.shortcut).font(Neon.mono(10)).foregroundStyle(Neon.faint) }
            }
            .padding(.horizontal, 8).padding(.vertical, 7)
            .background(Chamfer(cut: 8).fill(selected ? section.accent.opacity(0.12) : hover ? Neon.raised.opacity(0.6) : .clear))
            .overlay(alignment: .leading) {
                if selected { Rectangle().fill(section.accent).frame(width: 2).padding(.vertical, 6).glow(section.accent, radius: 3) }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hover = $0 }
        .animation(.easeOut(duration: 0.12), value: hover)
    }
}

struct SquareIconButton: ButtonStyle {
    var color: Color
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 12, weight: .bold))
            .foregroundStyle(Neon.void)
            .frame(width: 26, height: 26)
            .background(Chamfer(cut: 6).fill(color))
            .glow(color, radius: configuration.isPressed ? 1 : 3)
            .scaleEffect(configuration.isPressed ? 0.92 : 1)
    }
}

struct ConnectionBadge: View {
    @Environment(AppState.self) private var state
    var body: some View {
        let aiOK = state.dashboard?.ai.ok != false
        let color = state.connected ? (aiOK ? Neon.lime : Neon.amber) : Neon.red
        HStack(spacing: 10) {
            Pulse(color: color)
            VStack(alignment: .leading, spacing: 2) {
                Text(state.connected ? "LINK: SERVER" : "LINK DOWN")
                    .font(Neon.mono(10, .bold)).tracking(1).foregroundStyle(color)
                if let ai = state.dashboard?.ai {
                    Text(ai.ok ? "AI · \(ai.chatModel)" : "AI OFFLINE").font(Neon.mono(10)).foregroundStyle(Neon.dim).lineLimit(1)
                }
            }
            Spacer()
            if let web = state.webAppURL {
                Link(destination: web) { Image(systemName: "globe").foregroundStyle(Neon.dim) }
                    .buttonStyle(.plain).help("Open the web app: email, backups, notifications")
            }
            SettingsLink { Image(systemName: "gearshape.fill").foregroundStyle(Neon.dim) }.buttonStyle(.plain).help("Settings (⌘,)")
        }
        .padding(10)
        .background(Chamfer(cut: 7).fill(Neon.void.opacity(0.6)))
        .overlay(Chamfer(cut: 7).strokeBorder(color.opacity(0.35), lineWidth: 1))
    }
}

struct ErrorBanner: View {
    var message: String
    var dismiss: () -> Void
    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Neon.amber)
            VStack(alignment: .leading, spacing: 3) {
                Text("SYSTEM ALERT").font(Neon.mono(10, .bold)).tracking(1.2).foregroundStyle(Neon.amber)
                Text(message).font(.callout).foregroundStyle(Neon.text).textSelection(.enabled)
            }
            Spacer()
            Button(action: dismiss) { Image(systemName: "xmark") }.buttonStyle(.plain).foregroundStyle(Neon.dim)
        }
        .neonPanel(Neon.amber, cut: 10, padding: 12)
        .frame(maxWidth: 640)
    }
}

// MARK: - Capture

struct CaptureSheet: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var attachments: [Attachment] = []
    @State private var recorder = MemoRecorder()
    @State private var saving = false
    @FocusState private var focused: Bool

    private var canSave: Bool {
        !saving && !recorder.isRecording && (!text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !attachments.isEmpty)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                IconTile(icon: "plus", color: Neon.lime, size: 26)
                Text("QUICK CAPTURE").font(Neon.mono(14, .heavy)).tracking(1.5).foregroundStyle(Neon.text)
                Spacer()
                Text("→ inbox/").font(Neon.mono(11)).foregroundStyle(Neon.dim)
            }
            TextEditor(text: $text)
                .font(.system(size: 14))
                .focused($focused)
                .frame(minHeight: 150)
                .scrollContentBackground(.hidden)
                .padding(8)
                .background(Chamfer(cut: 8).fill(Neon.void))
                .overlay(Chamfer(cut: 8).strokeBorder(focused ? Neon.lime.opacity(0.7) : Neon.line, lineWidth: 1))
                .dropDestination(for: URL.self) { urls, _ in
                    let added = urls.compactMap(Media.attachment)
                    attachments += added
                    return !added.isEmpty
                }
            if !attachments.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(attachments) { a in AttachmentChip(attachment: a) { attachments.removeAll { $0.id == a.id } } }
                    }
                }
            }
            Text(hint).font(Neon.mono(10)).foregroundStyle(recorder.error == nil ? Neon.dim : Neon.red)
            HStack {
                Button {
                    attachments += Media.pick([.image, .audio]).compactMap(Media.attachment)
                } label: { Label("Photo / audio", systemImage: "paperclip") }
                    .buttonStyle(.neon(Neon.cyan, filled: false))
                    .disabled(recorder.isRecording)
                Button {
                    if recorder.isRecording {
                        if let memo = recorder.stop() { attachments.append(memo) }
                    } else {
                        Task { await recorder.start() }
                    }
                } label: {
                    Label(recorder.isRecording ? "Stop  \(recorder.clock)" : "Voice memo",
                          systemImage: recorder.isRecording ? "stop.circle.fill" : "record.circle")
                }
                .buttonStyle(.neon(recorder.isRecording ? Neon.red : Neon.magenta, filled: recorder.isRecording))
                Spacer()
                Button("Cancel") { _ = recorder.stop(); dismiss() }.buttonStyle(.neon(Neon.dim, filled: false)).keyboardShortcut(.cancelAction)
                Button(saving ? "Saving…" : "Save  ⌘↩") {
                    saving = true
                    Task {
                        if await state.capture(text, attachments: attachments) { dismiss() }
                        saving = false
                    }
                }
                .buttonStyle(.neon(Neon.lime))
                .keyboardShortcut(.return, modifiers: .command)
                .disabled(!canSave)
            }
        }
        .padding(22)
        .frame(width: 600)
        .background(Neon.panel)
        .preferredColorScheme(.dark)
        .onAppear { focused = true }
    }

    private var hint: String {
        if let e = recorder.error { return e }
        let ai = state.dashboard?.ai
        if attachments.contains(where: { !$0.isImage }) && ai?.audio != true {
            return "The server can't transcribe yet (\(ai?.audioError ?? "audio is off")). The recording is still saved."
        }
        if attachments.contains(where: \.isImage) && (ai?.visionModel ?? "").isEmpty {
            return "No vision model on the server yet, so photos are saved without a description."
        }
        if !attachments.isEmpty { return "Photos get a description and recordings a transcript, added to the note in a minute or two." }
        return "A thought, link or task. [[Note Name]] links notes · - [ ] makes a task · drop photos or audio here."
    }
}

struct MenuBarCapture: View {
    @Environment(AppState.self) private var state
    @Environment(\.openWindow) private var openWindow
    @State private var text = ""
    @State private var saved = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Pulse(color: state.connected ? Neon.lime : Neon.red)
                Text("SECOND//BRAIN").font(Neon.mono(12, .heavy)).tracking(1).foregroundStyle(Neon.text)
                Spacer()
                Button("Open") {
                    openWindow(id: "main")
                    NSApp.activate(ignoringOtherApps: true)
                }
                .buttonStyle(.neon(Neon.cyan, filled: false))
            }
            TextField("Capture a thought, link or - [ ] task", text: $text, axis: .vertical)
                .lineLimit(3...8)
                .neonField()
                .onSubmit(save)
            HStack {
                if saved { Label("Saved to inbox", systemImage: "checkmark").font(Neon.mono(10)).foregroundStyle(Neon.lime) }
                Spacer()
                Button("Save", action: save).buttonStyle(.neon(Neon.lime)).keyboardShortcut(.return, modifiers: .command)
                    .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            if let d = state.dashboard, !d.tasks.isEmpty {
                HUDLabel(text: "Open tasks", color: Neon.amber)
                ForEach(d.tasks.prefix(5)) { t in
                    Text("▢ " + t.display).font(.system(size: 12)).foregroundStyle(Neon.text).lineLimit(1)
                }
            }
        }
        .padding(16)
        .frame(width: 360)
        .background(Neon.panel)
        .preferredColorScheme(.dark)
    }

    private func save() {
        let t = text
        guard !t.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        Task {
            if await state.capture(t) {
                text = ""
                saved = true
                try? await Task.sleep(for: .seconds(2))
                saved = false
            }
        }
    }
}
