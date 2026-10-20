import SwiftUI
import CryptoKit
import CoreImage.CIFilterBuiltins

struct SettingsView: View {
    @Environment(AppState.self) private var state
    @State private var applying = false
    @State private var pairing = false

    var body: some View {
        @Bindable var state = state
        Form {
            Section {
                TextField("Server URL", text: $state.remoteURL, prompt: Text("http://100.x.y.z:7777"))
                SecureField("API token", text: $state.token)
                Text("Use the BRAIN_TOKEN value from /etc/brain/brain.env on the server. The token is stored in your Keychain.")
                    .font(.caption).foregroundStyle(.secondary)
                if !state.token.isEmpty {
                    Text("Token: \(tokenFingerprint(state.token)). The phone's Settings should show the same.")
                        .font(.caption.monospaced()).foregroundStyle(.secondary)
                }
                Button("Pair a phone…") { pairing = true }
                    .disabled(state.remoteURL.isEmpty)
            } header: {
                Text("Brain server")
            } footer: {
                Text("This app is a window onto your brain server: notes, AI and agents all run there. Email, backups and notifications are set up in the server's web app (the globe button in the sidebar).")
            }
            .sheet(isPresented: $pairing) { PairingSheet(url: state.remoteURL, token: state.token).environment(state) }

            ThemeSection()

            ModelsSection()

            Section("Voice") {
                Toggle("Read chat answers aloud", isOn: $state.speakAnswers)
                Text("Dictation uses Apple's on-device speech recognition; audio never leaves this Mac.")
                    .font(.caption).foregroundStyle(.secondary)
                if let ai = state.dashboard?.ai {
                    Label(ai.audio == true ? "Voice memos are transcribed on the brain server (whisper.cpp)"
                                           : "Voice memos aren't transcribed: \(ai.audioError ?? "audio is off on the server")",
                          systemImage: ai.audio == true ? "waveform.badge.checkmark" : "waveform.slash")
                        .font(.caption).foregroundStyle(ai.audio == true ? .green : .orange)
                }
            }

            Section {
                HStack {
                    if let ai = state.dashboard?.ai {
                        Label(ai.ok ? "AI ready: \(ai.chatModel) + \(ai.embedModel)" : (ai.error ?? "AI offline"),
                              systemImage: ai.ok ? "checkmark.circle.fill" : "xmark.octagon.fill")
                            .foregroundStyle(ai.ok ? .green : .red)
                    }
                    Spacer()
                    Button(applying ? "Connecting…" : "Apply & reconnect") {
                        applying = true
                        Task { await state.restart(); applying = false }
                    }
                    .buttonStyle(.neon(Neon.cyan))
                    .disabled(applying)
                }
            }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
        .background(GridBackdrop())
        .tint(Neon.cyan)
        .padding(.vertical)
    }
}

/// The theme is stored on the server, so it applies to every app.
private struct ThemeSection: View {
    @Environment(AppState.self) private var state
    @State private var themes: [ThemeInfo] = []

    var body: some View {
        Section("Theme") {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 110), spacing: 8)], spacing: 8) {
                ForEach(themes) { t in
                    Button {
                        state.applyTheme(t)
                        state.perform { try await state.api.setTheme(t.id) }
                    } label: {
                        VStack(alignment: .leading, spacing: 6) {
                            Text(t.name).font(.system(size: 11, weight: .semibold)).foregroundStyle(hex(t, "text"))
                            HStack(spacing: 3) {
                                ForEach(["primary", "secondary", "tertiary", "success"], id: \.self) { k in
                                    Circle().fill(hex(t, k)).frame(width: 12, height: 12)
                                }
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8)
                        .background(RoundedRectangle(cornerRadius: 8).fill(hex(t, "panel")))
                        .overlay(RoundedRectangle(cornerRadius: 8).stroke(t.id == state.themeID ? hex(t, "primary") : hex(t, "line"), lineWidth: t.id == state.themeID ? 2 : 1))
                    }
                    .buttonStyle(.plain)
                }
            }
            Text("Shared by the web, Mac and Android apps.").font(.caption).foregroundStyle(.secondary)
        }
        .task { themes = (try? await state.api.themes().themes) ?? [] }
    }

    private func hex(_ t: ThemeInfo, _ key: String) -> Color {
        Color(hex: Int(t.colors[key]?.dropFirst() ?? "888888", radix: 16) ?? 0x888888)
    }
}

/// Picks the server's chat and vision models from what Ollama has installed.
/// Changes apply at once, for every app connected to that server.
private struct ModelsSection: View {
    @Environment(AppState.self) private var state
    @State private var info: ModelsState?
    @State private var chat = ""
    @State private var vision = ""
    @State private var error: String?
    @State private var saving = false

    var body: some View {
        Section {
            if let info {
                Picker("Chat model", selection: $chat) {
                    ForEach(info.models.filter { $0.can("completion") }) { Text($0.label).tag($0.name) }
                }
                Picker("Vision model", selection: $vision) {
                    Text(info.models.first { $0.name == chat }?.can("vision") == true
                         ? "Automatic (\(chat) can see)" : "Automatic (none: chat model can't see)").tag("")
                    ForEach(info.models.filter { $0.can("vision") }) { Text($0.label).tag($0.name) }
                }
                LabeledContent("Embedding model", value: info.embedModel)
                HStack {
                    if let error { Text(error).font(.caption).foregroundStyle(.red) }
                    Spacer()
                    Button(saving ? "Switching…" : "Use these models") { Task { await apply() } }
                        .buttonStyle(.neon(Neon.violet))
                        .disabled(saving || (chat == info.chatModel && vision == info.visionModel))
                }
            } else if let error {
                Text(error).font(.caption).foregroundStyle(.red)
            } else {
                ProgressView().controlSize(.small)
            }
        } header: {
            Text("AI models")
        } footer: {
            Text("Listed from Ollama on the brain server. Add more with `ollama pull <model>` there. Vision models such as qwen3-vl:4b describe photos and answer questions about images. The embedding model is set in brain.env; changing it re-indexes every note.")
        }
        .task(id: state.connected) { await load() }
    }

    private func load() async {
        guard state.connected else { return }
        do {
            let m = try await state.api.models()
            info = m; chat = m.chatModel; vision = m.visionModel; error = nil
        } catch is CancellationError {
        } catch { self.error = error.localizedDescription }
    }

    private func apply() async {
        saving = true
        defer { saving = false }
        do {
            let m = try await state.api.setModels(chat: chat, vision: vision)
            info = m; chat = m.chatModel; vision = m.visionModel; error = nil
            await state.refresh()
        } catch { self.error = error.localizedDescription }
    }
}

/// "64 characters · 5505…13c6 · check 64f555", matching the Android app, so
/// the two can be compared without showing the token.
func tokenFingerprint(_ token: String) -> String {
    guard token.count >= 10 else { return "\(token.count) characters" }
    let check = SHA256.hash(data: Data(token.utf8)).map { String(format: "%02x", $0) }.joined().prefix(6)
    return "\(token.count) characters · \(token.prefix(4))…\(token.suffix(4)) · check \(check)"
}

/// A QR code the Android app scans to fill in the server URL and token, so
/// the 64-character token never has to be typed.
private struct PairingSheet: View {
    let url: String
    let token: String
    @Environment(\.dismiss) private var dismiss
    @Environment(AppState.self) private var state
    @State private var code: String?
    @State private var codeError: String?
    @State private var expires = Date()

    private func makeCode() async {
        do {
            let c = try await state.api.pairStart()
            code = c.code
            expires = Date().addingTimeInterval(TimeInterval(c.expires_in))
            codeError = nil
        } catch {
            codeError = "Couldn't make a code: \(error.localizedDescription)"
        }
    }

    private var qr: NSImage? {
        var c = URLComponents()
        c.scheme = "secondbrain"
        c.host = "pair"
        c.queryItems = [URLQueryItem(name: "url", value: url), URLQueryItem(name: "token", value: token)]
        guard let text = c.string else { return nil }
        let f = CIFilter.qrCodeGenerator()
        f.message = Data(text.utf8)
        f.correctionLevel = "M"
        guard let out = f.outputImage?.transformed(by: CGAffineTransform(scaleX: 10, y: 10)) else { return nil }
        let rep = NSCIImageRep(ciImage: out)
        let img = NSImage(size: rep.size)
        img.addRepresentation(rep)
        return img
    }

    var body: some View {
        VStack(spacing: 14) {
            Text("Pair a phone").font(.title2.bold())
            Text("On the phone: Second Brain → Settings → enter this server address and code.")
                .foregroundStyle(.secondary).multilineTextAlignment(.center)
            Text(url).font(.system(.title3, design: .monospaced)).textSelection(.enabled)
            if let code {
                Text(code.prefix(3) + " " + code.suffix(3))
                    .font(.system(size: 44, weight: .bold, design: .monospaced))
                    .textSelection(.enabled)
                TimelineView(.periodic(from: .now, by: 1)) { ctx in
                    let left = max(0, Int(expires.timeIntervalSince(ctx.date)))
                    Text(left > 0 ? "Pairing code · works once · \(left / 60):\(String(format: "%02d", left % 60)) left" : "Expired")
                        .font(.caption).foregroundStyle(left > 0 ? Color.secondary : Color.orange)
                }
                Button("New code") { Task { await makeCode() } }.controlSize(.small)
            } else if let codeError {
                Text(codeError).font(.caption).foregroundStyle(.red)
            } else {
                ProgressView()
            }
            Divider()
            Text("Or scan this with the Second Brain app:").font(.caption).foregroundStyle(.secondary)
            if let code = qr {
                Image(nsImage: code).interpolation(.none).resizable().frame(width: 200, height: 200)
                    .padding(12).background(.white, in: RoundedRectangle(cornerRadius: 8))
            }
            Text("The QR code contains your API token. Close this when you're done and don't screenshot it.")
                .font(.caption).foregroundStyle(.orange)
            Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
        }
        .padding(28)
        .frame(width: 420)
        .task { await makeCode() }
    }
}
