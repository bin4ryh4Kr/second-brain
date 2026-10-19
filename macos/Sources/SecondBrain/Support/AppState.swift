import SwiftUI

enum NavSection: String, CaseIterable, Identifiable {
    case dashboard = "Mission Control", chat = "Chat", notes = "Notes", feed = "Research Feed",
         ideas = "Ideas", agents = "Agents", graph = "Graph"
    var id: String { rawValue }
    var icon: String {
        switch self {
        case .dashboard: "gauge.with.dots.needle.67percent"
        case .chat: "bubble.left.and.text.bubble.right"
        case .notes: "note.text"
        case .feed: "antenna.radiowaves.left.and.right"
        case .ideas: "lightbulb"
        case .agents: "cpu"
        case .graph: "circle.hexagongrid"
        }
    }
}

enum ServerMode: String, CaseIterable, Identifiable {
    case local = "This Mac", remote = "Remote server"
    var id: String { rawValue }
}

@MainActor
@Observable
final class AppState {
    // Settings (UserDefaults; token in Keychain)
    var mode: ServerMode = ServerMode(rawValue: UserDefaults.standard.string(forKey: "mode") ?? "") ?? .local {
        didSet { UserDefaults.standard.set(mode.rawValue, forKey: "mode") }
    }
    var remoteURL: String = UserDefaults.standard.string(forKey: "remoteURL") ?? "" {
        didSet { UserDefaults.standard.set(remoteURL, forKey: "remoteURL") }
    }
    var token: String = Keychain.get("token") { didSet { Keychain.set("token", token) } }
    var vaultPath: String = UserDefaults.standard.string(forKey: "vaultPath") ?? "~/Brain" {
        didSet { UserDefaults.standard.set(vaultPath, forKey: "vaultPath") }
    }
    var chatModel: String = UserDefaults.standard.string(forKey: "chatModel") ?? "qwen3:4b-instruct" {
        didSet { UserDefaults.standard.set(chatModel, forKey: "chatModel") }
    }
    var runAgentsLocally: Bool = UserDefaults.standard.object(forKey: "runAgents") as? Bool ?? true {
        didSet { UserDefaults.standard.set(runAgentsLocally, forKey: "runAgents") }
    }
    var speakAnswers: Bool = UserDefaults.standard.bool(forKey: "speakAnswers") {
        didSet { UserDefaults.standard.set(speakAnswers, forKey: "speakAnswers") }
    }

    // Live data
    var section: NavSection? = .dashboard
    var dashboard: Dashboard?
    var agents: [AgentInfo] = []
    var connected = false
    var lastError: String?
    var openNotePath: String?
    var chat: [ChatMessage] = []
    var refreshTick = 0 // bumps on server events so views can reload

    let server = LocalServer()
    private var eventsTask: Task<Void, Never>?

    /// Set only by snapshot mode, so it never touches saved settings.
    var overrideBase: URL?

    var api: APIClient {
        if let overrideBase { return APIClient(base: overrideBase, token: "") }
        return switch mode {
        case .local: APIClient(base: URL(string: "http://127.0.0.1:\(LocalServer.port)")!, token: "")
        case .remote: APIClient(base: URL(string: remoteURL) ?? URL(string: "http://127.0.0.1:7777")!, token: token)
        }
    }

    func start() async {
        if mode == .local {
            server.start(vault: vaultPath, chatModel: chatModel, runAgents: runAgentsLocally)
            if let e = server.lastError { lastError = e }
        } else {
            server.stop()
        }
        await waitForServer()
        await refresh()
        listenForEvents()
    }

    func restart() async {
        eventsTask?.cancel()
        connected = false
        dashboard = nil
        await start()
    }

    private func waitForServer() async {
        for _ in 0..<40 {
            if (try? await api.health()) != nil { connected = true; return }
            try? await Task.sleep(for: .milliseconds(250))
        }
        connected = false
        if lastError == nil {
            lastError = mode == .local
                ? "Local brain server didn't start. See log: \(server.logURL.path)"
                : "Can't reach \(remoteURL). Check the URL, token and that the server is running."
        }
    }

    func refresh() async {
        do {
            dashboard = try await api.dashboard()
            agents = try await api.agents()
            connected = true
            lastError = nil
        } catch is CancellationError {
        } catch {
            connected = false
            lastError = error.localizedDescription
        }
    }

    /// Shows an error banner, ignoring cancellations from views that went away.
    func report(_ error: Error) {
        if error is CancellationError || (error as? URLError)?.code == .cancelled { return }
        lastError = error.localizedDescription
    }

    /// Reloads the dashboard whenever the server reports a change, so agent
    /// output shows up live.
    private func listenForEvents() {
        eventsTask?.cancel()
        eventsTask = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                do {
                    var last = Date.distantPast
                    for try await _ in self.api.events() {
                        // Coalesce bursts (an agent writing several notes).
                        if Date().timeIntervalSince(last) > 1.5 {
                            last = Date()
                            try? await Task.sleep(for: .milliseconds(400))
                            await self.refresh()
                            self.refreshTick += 1
                        }
                    }
                } catch {}
                try? await Task.sleep(for: .seconds(5))
            }
        }
    }

    func open(_ path: String) {
        openNotePath = path
        section = .notes
    }

    func capture(_ text: String, attachments: [Attachment] = []) async -> Bool {
        do {
            try await api.capture(text, attachments: attachments)
            await refresh()
            return true
        } catch {
            lastError = error.localizedDescription
            return false
        }
    }

    func perform(_ work: @escaping () async throws -> Void) {
        Task {
            do { try await work(); await refresh() }
            catch { report(error) }
        }
    }
}
