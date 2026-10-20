import SwiftUI

enum NavSection: String, CaseIterable, Identifiable {
    case dashboard = "Mission Control", inbox = "Inbox", chat = "Chat", notes = "Notes", feed = "Research Feed",
         ideas = "Ideas", agents = "Agents", graph = "Graph"
    var id: String { rawValue }
    var icon: String {
        switch self {
        case .dashboard: "gauge.with.dots.needle.67percent"
        case .inbox: "tray.and.arrow.down"
        case .chat: "bubble.left.and.text.bubble.right"
        case .notes: "note.text"
        case .feed: "antenna.radiowaves.left.and.right"
        case .ideas: "lightbulb"
        case .agents: "cpu"
        case .graph: "circle.hexagongrid"
        }
    }
}

@MainActor
@Observable
final class AppState {
    // Settings (UserDefaults; token in Keychain). The app is only a window
    // onto the brain server: notes, AI and agents all live there.
    var remoteURL: String = UserDefaults.standard.string(forKey: "remoteURL") ?? "" {
        didSet { UserDefaults.standard.set(remoteURL, forKey: "remoteURL") }
    }
    var token: String = Keychain.get("token") { didSet { Keychain.set("token", token) } }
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
    var inboxCount = 0
    /// Changes when the server's theme changes; the root view is rebuilt.
    var themeID = "neon"

    init() {
        // Start in the last theme, so the window doesn't draw in Neon and
        // then rebuild itself once the server answers.
        if let data = UserDefaults.standard.data(forKey: "theme"),
           let theme = try? JSONDecoder().decode(ThemeInfo.self, from: data) {
            Neon.palette = Neon.Palette(theme)
            themeID = theme.id
        }
    }

    private var eventsTask: Task<Void, Never>?

    /// Set only by snapshot mode, so it never touches saved settings.
    var overrideBase: URL?
    var overrideToken = ""

    var api: APIClient {
        if let overrideBase { return APIClient(base: overrideBase, token: overrideToken) }
        return APIClient(base: URL(string: remoteURL) ?? URL(string: "http://127.0.0.1:7777")!, token: token)
    }

    /// The server's own web app, for features this app links to (email,
    /// backups, notifications).
    var webAppURL: URL? { URL(string: remoteURL) }

    func start() async {
        if remoteURL.isEmpty {
            lastError = "Connect to your brain server: Settings (⌘,) → server URL and API token."
            return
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
            lastError = "Can't reach \(remoteURL). Check the URL, the VPN and that the server is running."
        }
    }

    func refresh() async {
        do {
            dashboard = try await api.dashboard()
            agents = try await api.agents()
            inboxCount = (try? await api.inbox().items.count) ?? dashboard?.stats.inbox ?? 0
            await loadTheme()
            connected = true
            lastError = nil
        } catch is CancellationError {
        } catch {
            connected = false
            lastError = error.localizedDescription
        }
    }

    /// Applies the theme chosen on the server (in any app).
    func loadTheme() async {
        guard let t = try? await api.themes(), let theme = t.themes.first(where: { $0.id == t.current }) else { return }
        applyTheme(theme)
    }

    func applyTheme(_ theme: ThemeInfo) {
        let p = Neon.Palette(theme)
        guard p != Neon.palette || themeID != theme.id else { return }
        Neon.palette = p
        themeID = theme.id
        if let data = try? JSONEncoder().encode(theme) { UserDefaults.standard.set(data, forKey: "theme") }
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
