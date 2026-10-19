import SwiftUI

struct SettingsView: View {
    @Environment(AppState.self) private var state
    @State private var applying = false

    var body: some View {
        @Bindable var state = state
        Form {
            Section {
                Picker("Brain server", selection: $state.mode) {
                    ForEach(ServerMode.allCases) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented)
            } footer: {
                Text(state.mode == .local
                     ? "The app runs its own brain server and uses Ollama on this Mac."
                     : "Connect to the brain server on your Ubuntu machine (e.g. over Tailscale).")
            }

            if state.mode == .local {
                Section("This Mac") {
                    TextField("Vault folder", text: $state.vaultPath)
                    Toggle("Run scheduled agents on this Mac", isOn: $state.runAgentsLocally)
                    HStack {
                        Button("Reveal vault in Finder") {
                            NSWorkspace.shared.open(URL(fileURLWithPath: (state.vaultPath as NSString).expandingTildeInPath))
                        }
                        Button("Open server log") { NSWorkspace.shared.open(state.server.logURL) }
                    }
                }
            } else {
                Section("Remote server") {
                    TextField("Server URL", text: $state.remoteURL, prompt: Text("http://100.x.y.z:7777"))
                    SecureField("API token", text: $state.token)
                    Text("Use the BRAIN_TOKEN value from /etc/brain/brain.env on the server. The token is stored in your Keychain.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }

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
