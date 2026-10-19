import SwiftUI

struct ChatView: View {
    @Environment(AppState.self) private var state
    @State private var input = ""
    @State private var streaming = false
    @State private var partial = ""
    @State private var speech = SpeechInput()
    @State private var saveToBrain = false
    @State private var streamTask: Task<Void, Never>?
    @State private var images: [Attachment] = [] // waiting to be sent with the next question
    @FocusState private var inputFocused: Bool

    private var canSee: Bool { !(state.dashboard?.ai.visionModel ?? "").isEmpty }

    private let suggestions = [
        "What did my research agents find this week?",
        "Summarize my open tasks and what to do first",
        "What content should I make next, based on my notes?",
    ]

    var body: some View {
        @Bindable var state = state
        VStack(spacing: 0) {
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 18) {
                        if state.chat.isEmpty && !streaming { welcome }
                        ForEach(state.chat) { m in Bubble(message: m) }
                        if streaming {
                            Bubble(message: ChatMessage(role: "assistant", content: partial.isEmpty ? "…" : partial))
                        }
                        Color.clear.frame(height: 1).id("bottom")
                    }
                    .padding(24)
                    .frame(maxWidth: 860)
                    .frame(maxWidth: .infinity)
                }
                .onChange(of: partial) { proxy.scrollTo("bottom", anchor: .bottom) }
                .onChange(of: state.chat.count) { proxy.scrollTo("bottom", anchor: .bottom) }
            }
            composer
        }
        .dropDestination(for: URL.self) { urls, _ in
            let picked = urls.compactMap(Media.imageAttachment)
            images += picked.prefix(4 - min(4, images.count))
            return !picked.isEmpty
        }
        .navigationTitle("")
        .toolbar {
            ToolbarItemGroup {
                Toggle(isOn: $state.speakAnswers) { Label("Speak answers", systemImage: state.speakAnswers ? "speaker.wave.2.fill" : "speaker.slash") }
                    .help("Read answers aloud")
                Toggle(isOn: $saveToBrain) { Label("Save chats", systemImage: saveToBrain ? "tray.and.arrow.down.fill" : "tray.and.arrow.down") }
                    .help("Save each answer as a note in chats/")
                Button { state.chat = []; Speaker.shared.stop() } label: { Label("New chat", systemImage: "square.and.pencil") }
                    .disabled(streaming)
            }
        }
        .onChange(of: speech.transcript) { if speech.isListening { input = speech.transcript } }
        .onChange(of: speech.isListening) { was, now in
            // Releasing the mic sends what was heard, like a walkie-talkie.
            if was && !now && !input.trimmingCharacters(in: .whitespaces).isEmpty { send() }
        }
        .onChange(of: speech.error) { if let e = speech.error { state.lastError = e } }
        .onAppear { inputFocused = true }
    }

    private var welcome: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack(spacing: 14) {
                IconTile(icon: "brain.head.profile", color: Neon.magenta, size: 46)
                VStack(alignment: .leading, spacing: 4) {
                    HUDLabel(text: "Neural link ready", color: Neon.magenta)
                    Text("ASK YOUR BRAIN").font(Neon.display(28)).tracking(1.5).foregroundStyle(Neon.text).glow(Neon.magenta, radius: 4)
                }
            }
            Text("Answers come from your own notes, with links to the sources. Everything runs on your local AI.")
                .font(.system(size: 13)).foregroundStyle(Neon.dim)
            VStack(spacing: 8) {
                ForEach(Array(suggestions.enumerated()), id: \.offset) { i, s in
                    let c = [Neon.cyan, Neon.amber, Neon.lime][i % 3]
                    HoverRow(color: c) { input = s; send() } content: {
                        Image(systemName: "arrow.right").foregroundStyle(c)
                        Text(s).font(.system(size: 13)).foregroundStyle(Neon.text)
                        Spacer()
                    }
                    .overlay(Chamfer(cut: 5).strokeBorder(c.opacity(0.3)))
                }
            }
        }
        .neonPanel(Neon.magenta, cut: 16, padding: 22)
        .padding(.top, 30)
    }

    private var composer: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !images.isEmpty {
                HStack(spacing: 6) {
                    ForEach(images) { a in AttachmentChip(attachment: a) { images.removeAll { $0.id == a.id } } }
                    if !canSee {
                        Text("No vision model on the server yet: pick one in Settings").font(Neon.mono(10)).foregroundStyle(Neon.amber)
                    }
                }
            }
            composerRow
        }
        .padding(14)
        .background(Neon.panel.opacity(0.9))
        .overlay(alignment: .top) { Rectangle().fill(Neon.line).frame(height: 1) }
    }

    private var composerRow: some View {
        HStack(alignment: .bottom, spacing: 10) {
            Button {
                images += Media.pick([.image]).compactMap(Media.imageAttachment).prefix(4 - min(4, images.count))
            } label: {
                Image(systemName: "photo.badge.plus")
                    .font(.system(size: 15, weight: .bold)).foregroundStyle(Neon.cyan)
                    .frame(width: 38, height: 38)
                    .background(Chamfer(cut: 8).fill(Neon.cyan.opacity(0.1)))
                    .overlay(Chamfer(cut: 8).strokeBorder(Neon.cyan.opacity(0.5)))
            }
            .buttonStyle(.plain)
            .help(canSee ? "Attach an image (or drop one here)" : "Attach an image. Needs a vision model on the server: see Settings")
            .disabled(streaming || images.count >= 4)

            Button { Task { await speech.toggle() } } label: {
                Image(systemName: speech.isListening ? "waveform" : "mic.fill")
                    .font(.system(size: 15, weight: .bold))
                    .foregroundStyle(speech.isListening ? Neon.void : Neon.magenta)
                    .frame(width: 38, height: 38)
                    .background(Chamfer(cut: 8).fill(speech.isListening ? Neon.red : Neon.magenta.opacity(0.1)))
                    .overlay(Chamfer(cut: 8).strokeBorder(speech.isListening ? Neon.red : Neon.magenta.opacity(0.6)))
                    .glow(speech.isListening ? Neon.red : Neon.magenta, radius: speech.isListening ? 6 : 2)
                    .symbolEffect(.variableColor.iterative, isActive: speech.isListening)
            }
            .buttonStyle(.plain)
            .help(speech.isListening ? "Stop and send" : "Talk (on-device dictation)")
            .disabled(streaming)

            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(">").font(Neon.mono(15, .bold)).foregroundStyle(Neon.cyan)
                TextField(speech.isListening ? "Listening…" : "Ask anything — ⏎ to send", text: $input, axis: .vertical)
                    .textFieldStyle(.plain)
                    .font(.system(size: 14))
                    .foregroundStyle(Neon.text)
                    .lineLimit(1...8)
                    .focused($inputFocused)
                    .onSubmit(send)
            }
            .padding(.horizontal, 12).padding(.vertical, 10)
            .background(Chamfer(cut: 8).fill(Neon.void.opacity(0.85)))
            .overlay(Chamfer(cut: 8).strokeBorder(inputFocused ? Neon.cyan.opacity(0.7) : Neon.line, lineWidth: 1))
            .glow(inputFocused ? Neon.cyan : .clear, radius: 3)

            if streaming {
                Button { streamTask?.cancel() } label: { Image(systemName: "stop.fill") }
                    .buttonStyle(SquareIconButton(color: Neon.red)).help("Stop").frame(height: 38)
            } else {
                Button(action: send) { Image(systemName: "arrow.up") }
                    .buttonStyle(SquareIconButton(color: Neon.cyan))
                    .disabled(input.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && images.isEmpty)
                    .frame(height: 38)
            }
        }
    }

    private func send() {
        let q = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty || !images.isEmpty, !streaming else { return }
        input = ""
        Speaker.shared.stop()
        state.chat.append(ChatMessage(role: "user", content: q, images: images.map(\.data)))
        images = []
        streaming = true
        partial = ""
        let history = state.chat
        let save = saveToBrain
        streamTask = Task {
            var sources: [Source] = []
            var answer = ""
            do {
                for try await ev in state.api.chat(history, save: save) {
                    if let d = ev.delta { partial += d }
                    if ev.done == true { answer = ev.answer ?? partial; sources = ev.sources ?? [] }
                }
            } catch is CancellationError {
            } catch {
                state.report(error)
            }
            if answer.isEmpty { answer = partial }
            if !answer.isEmpty {
                state.chat.append(ChatMessage(role: "assistant", content: answer, sources: sources))
                if state.speakAnswers { Speaker.shared.speak(answer) }
            }
            partial = ""
            streaming = false
            inputFocused = true
        }
    }
}

struct Bubble: View {
    @Environment(AppState.self) private var state
    var message: ChatMessage

    var body: some View {
        let user = message.role == "user"
        let c = user ? Neon.cyan : Neon.magenta
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Rectangle().fill(c).frame(width: 6, height: 6).rotationEffect(.degrees(45)).glow(c, radius: 2)
                Text(user ? "YOU" : "BRAIN").font(Neon.mono(10, .bold)).tracking(1.4).foregroundStyle(c)
            }
            if user {
                if !message.images.isEmpty {
                    HStack(spacing: 8) {
                        ForEach(Array(message.images.enumerated()), id: \.offset) { _, d in
                            if let img = NSImage(data: d) {
                                Image(nsImage: img).resizable().scaledToFit().frame(maxWidth: 220, maxHeight: 160)
                                    .overlay(Chamfer(cut: 5).strokeBorder(Neon.line))
                            }
                        }
                    }
                }
                if !message.content.isEmpty {
                    Text(message.content).font(.system(size: 14, weight: .medium)).foregroundStyle(Neon.text).textSelection(.enabled)
                }
            } else {
                MarkdownView(text: message.content)
                    .environment(\.openURL, OpenURLAction { url in
                        guard url.scheme == "brain" else { return .systemAction }
                        let name = String((url.path.removingPercentEncoding ?? url.path).dropFirst())
                        Task { if let p = try? await state.api.resolve(name), !p.isEmpty { state.open(p) } }
                        return .handled
                    })
            }
            if !message.sources.isEmpty { FlowSources(sources: message.sources) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .modifier(BubbleStyle(user: user, color: c))
    }
}

private struct BubbleStyle: ViewModifier {
    var user: Bool
    var color: Color
    func body(content: Content) -> some View {
        if user {
            content.padding(.vertical, 4).padding(.leading, 12)
                .overlay(alignment: .leading) { Rectangle().fill(color.opacity(0.7)).frame(width: 2) }
        } else {
            content.neonPanel(color, cut: 12, padding: 16)
        }
    }
}

struct FlowSources: View {
    @Environment(AppState.self) private var state
    var sources: [Source]
    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HUDLabel(text: "Sources · \(sources.count)", color: Neon.faint)
            ForEach(sources) { s in
                HoverRow(color: Neon.accent(for: folderOf(s.path))) { state.open(s.path) } content: {
                    Image(systemName: "doc.text").foregroundStyle(Neon.accent(for: folderOf(s.path)))
                    Text(s.title).font(.system(size: 12)).foregroundStyle(Neon.text).lineLimit(1)
                    Spacer()
                }
            }
        }
        .padding(.top, 4)
    }
}
