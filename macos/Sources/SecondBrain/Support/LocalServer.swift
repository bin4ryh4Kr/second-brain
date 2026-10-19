import Foundation

/// Runs the bundled `brain` binary when the app is in "This Mac" mode, so the
/// app works with no separate install. In "Remote" mode it does nothing.
@MainActor
final class LocalServer {
    static let port = 7777
    private var process: Process?
    private(set) var lastError: String?

    var binaryURL: URL? {
        if let u = Bundle.main.url(forResource: "brain", withExtension: nil) { return u }
        // Dev fallback: running via `swift run` next to the repo.
        let dev = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("server/brain")
        return FileManager.default.isExecutableFile(atPath: dev.path) ? dev : nil
    }

    var logURL: URL {
        let dir = FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask)[0].appendingPathComponent("Logs/SecondBrain")
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir.appendingPathComponent("brain-server.log")
    }

    var isRunning: Bool { process?.isRunning ?? false }

    /// Speech model for voice memos in "This Mac" mode (see README: Audio).
    static var whisperModel: URL {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("SecondBrain/ggml-base.bin")
    }

    func start(vault: String, chatModel: String, runAgents: Bool) {
        stop()
        lastError = nil
        guard let bin = binaryURL else {
            lastError = "The brain server binary isn't bundled with this app. Rebuild with macos/build.sh."
            return
        }
        // Another instance (e.g. started from Terminal) may already be serving.
        if portInUse() { return }
        let p = Process()
        p.executableURL = bin
        p.arguments = ["serve", "--vault", (vault as NSString).expandingTildeInPath,
                       "--addr", "127.0.0.1:\(Self.port)", "--chat-model", chatModel] + (runAgents ? [] : ["--no-agents"])
        var env = ProcessInfo.processInfo.environment
        env.removeValue(forKey: "BRAIN_TOKEN")
        // Apps opened from Finder get a bare PATH; Homebrew's whisper-cli and
        // ffmpeg live in /opt/homebrew/bin.
        env["PATH"] = "/opt/homebrew/bin:/usr/local/bin:" + (env["PATH"] ?? "/usr/bin:/bin")
        if env["BRAIN_WHISPER_MODEL"] == nil, FileManager.default.fileExists(atPath: Self.whisperModel.path) {
            env["BRAIN_WHISPER_MODEL"] = Self.whisperModel.path
        }
        p.environment = env
        FileManager.default.createFile(atPath: logURL.path, contents: nil)
        if let h = try? FileHandle(forWritingTo: logURL) {
            p.standardOutput = h
            p.standardError = h
        }
        do {
            try p.run()
            process = p
        } catch {
            lastError = "Couldn't start brain server: \(error.localizedDescription)"
        }
    }

    func stop() {
        if let p = process, p.isRunning { p.terminate(); p.waitUntilExit() }
        process = nil
    }

    private func portInUse() -> Bool {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        defer { close(fd) }
        var addr = sockaddr_in()
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = in_port_t(UInt16(Self.port).bigEndian)
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        let r = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        }
        return r == 0
    }
}
