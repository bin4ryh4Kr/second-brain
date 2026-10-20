import Foundation

struct APIError: LocalizedError {
    var message: String
    var errorDescription: String? { message }
}

/// Thin async client for the brain HTTP API.
struct APIClient {
    var base: URL
    var token: String

    private static let session: URLSession = {
        let cfg = URLSessionConfiguration.default
        cfg.timeoutIntervalForRequest = 600 // local models can be slow to start streaming
        cfg.timeoutIntervalForResource = 3600
        return URLSession(configuration: cfg)
    }()

    private static let decoder: JSONDecoder = {
        // No key strategy: it would also rewrite frontmatter keys inside `meta`.
        JSONDecoder()
    }()

    private static let encoder: JSONEncoder = {
        JSONEncoder()
    }()

    private func url(_ path: String, query: [String: String] = [:]) -> URL {
        var c = URLComponents(url: base.appendingPathComponent("api"), resolvingAgainstBaseURL: false)!
        // Note paths contain "/" and spaces; percent-encode each segment.
        let segments = path.split(separator: "/", omittingEmptySubsequences: true).map {
            String($0).addingPercentEncoding(withAllowedCharacters: .urlPathAllowed.subtracting(CharacterSet(charactersIn: "/?#"))) ?? String($0)
        }
        c.percentEncodedPath += "/" + segments.joined(separator: "/")
        if !query.isEmpty { c.queryItems = query.map { URLQueryItem(name: $0.key, value: $0.value) } }
        return c.url!
    }

    private func request(_ method: String, _ path: String, query: [String: String] = [:], body: Encodable? = nil) throws -> URLRequest {
        var r = URLRequest(url: url(path, query: query))
        r.httpMethod = method
        if !token.isEmpty { r.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let body {
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
            r.httpBody = try Self.encoder.encode(AnyEncodable(body))
        }
        return r
    }

    private func send<T: Decodable>(_ r: URLRequest, as: T.Type) async throws -> T {
        let (data, resp) = try await perform(r)
        _ = resp
        if T.self == Empty.self { return Empty() as! T }
        do { return try Self.decoder.decode(T.self, from: data) }
        catch { throw APIError(message: "Unexpected response from server: \(error.localizedDescription)") }
    }

    private func perform(_ r: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let data: Data, resp: URLResponse
        do { (data, resp) = try await Self.session.data(for: r) }
        catch {
            // A view went away mid-request: not a connection problem.
            if (error as? URLError)?.code == .cancelled || error is CancellationError || Task.isCancelled { throw CancellationError() }
            throw APIError(message: "Can't reach brain server at \(base.absoluteString). \(error.localizedDescription)")
        }
        let http = resp as! HTTPURLResponse
        if http.statusCode >= 300 {
            let msg = (try? JSONDecoder().decode([String: String].self, from: data))?["error"] ?? HTTPURLResponse.localizedString(forStatusCode: http.statusCode)
            throw APIError(message: msg)
        }
        return (data, http)
    }

    struct Empty: Decodable {}

    // MARK: endpoints

    func health() async throws { _ = try await perform(request("GET", "health")) }
    func dashboard() async throws -> Dashboard { try await send(request("GET", "dashboard"), as: Dashboard.self) }
    func themes() async throws -> ThemesResponse { try await send(request("GET", "themes"), as: ThemesResponse.self) }
    func setTheme(_ id: String) async throws {
        _ = try await send(request("PUT", "settings", body: ["theme": id]), as: Empty.self)
    }
    struct PairCode: Decodable { var code: String; var expires_in: Int }
    func pairStart() async throws -> PairCode { try await send(request("POST", "pair/start"), as: PairCode.self) }
    func inbox() async throws -> InboxResponse { try await send(request("GET", "inbox"), as: InboxResponse.self) }
    func file(_ path: String, folder: String, tags: [String], title: String) async throws {
        struct Body: Encodable { var path, folder: String; var tags: [String]; var title: String }
        _ = try await send(request("POST", "inbox/file", body: Body(path: path, folder: folder, tags: tags, title: title)), as: Empty.self)
    }
    func suggestAll() async throws {
        _ = try await send(request("POST", "inbox/suggest", body: [String: String]()), as: Empty.self)
    }
    func notes(prefix: String = "") async throws -> [NoteSummary] {
        try await send(request("GET", "notes", query: ["prefix": prefix, "limit": "2000"]), as: [NoteSummary].self)
    }
    func note(_ path: String) async throws -> NoteResponse { try await send(request("GET", "notes/" + path), as: NoteResponse.self) }

    struct NoteInput: Encodable { var title: String; var tags: [String]; var body: String; var meta: [String: JSONValue]? }
    @discardableResult
    func save(path: String, _ input: NoteInput) async throws -> Note { try await send(request("PUT", "notes/" + path, body: input), as: Note.self) }
    func delete(_ path: String) async throws { _ = try await perform(request("DELETE", "notes/" + path)) }
    func search(_ q: String) async throws -> [Hit] { try await send(request("GET", "search", query: ["q": q, "limit": "30"]), as: [Hit].self) }
    struct CaptureBody: Encodable { var text: String; var source: String; var attachments: [Attachment] }
    @discardableResult
    func capture(_ text: String, attachments: [Attachment] = [], source: String = "mac") async throws -> Note {
        try await send(request("POST", "capture", body: CaptureBody(text: text, source: source, attachments: attachments)), as: Note.self)
    }
    func models() async throws -> ModelsState { try await send(request("GET", "models"), as: ModelsState.self) }
    struct ModelsBody: Encodable { var chat_model: String; var vision_model: String }
    @discardableResult
    func setModels(chat: String, vision: String) async throws -> ModelsState {
        try await send(request("PUT", "models", body: ModelsBody(chat_model: chat, vision_model: vision)), as: ModelsState.self)
    }
    /// Bytes of an attachment in the vault (image or recording).
    func file(_ path: String) async throws -> Data { try await perform(request("GET", "files/" + path)).0 }
    func resolve(_ name: String) async throws -> String {
        try await send(request("GET", "resolve", query: ["name": name]), as: [String: String].self)["path"] ?? ""
    }
    func graph() async throws -> GraphData { try await send(request("GET", "graph"), as: GraphData.self) }
    func agents() async throws -> [AgentInfo] { try await send(request("GET", "agents"), as: [AgentInfo].self) }
    func runAgent(_ name: String) async throws { _ = try await perform(request("POST", "agents/run", body: ["agent": name])) }
    func runs(agent: String = "") async throws -> [AgentRun] {
        try await send(request("GET", "runs", query: ["agent": agent, "limit": "30"]), as: [AgentRun].self)
    }
    func completeTask(_ t: BrainTask) async throws { _ = try await perform(request("POST", "tasks/complete", body: ["path": t.path, "text": t.text])) }

    struct ChatTurn: Encodable { var role: String; var content: String; var images: [String]? }
    struct ChatBody: Encodable { var messages: [ChatTurn]; var save: Bool }
    /// Streams NDJSON chat events.
    func chat(_ history: [ChatMessage], save: Bool = false) -> AsyncThrowingStream<ChatEvent, Error> {
        AsyncThrowingStream { cont in
            let task = Task {
                do {
                    let body = ChatBody(messages: history.map {
                        ChatTurn(role: $0.role, content: $0.content,
                                 images: $0.images.isEmpty ? nil : $0.images.map { $0.base64EncodedString() })
                    }, save: save)
                    let r = try request("POST", "chat", body: body)
                    let (bytes, resp) = try await Self.session.bytes(for: r)
                    if let http = resp as? HTTPURLResponse, http.statusCode >= 300 {
                        throw APIError(message: "Chat failed (\(http.statusCode))")
                    }
                    for try await line in bytes.lines {
                        guard let data = line.data(using: .utf8), let ev = try? Self.decoder.decode(ChatEvent.self, from: data) else { continue }
                        cont.yield(ev)
                        if let e = ev.error { throw APIError(message: e) }
                    }
                    cont.finish()
                } catch {
                    cont.finish(throwing: error)
                }
            }
            cont.onTermination = { _ in task.cancel() }
        }
    }

    /// Server-Sent Events: yields event type names ("note", "run", "sync").
    func events() -> AsyncThrowingStream<String, Error> {
        AsyncThrowingStream { cont in
            let task = Task {
                do {
                    var r = try request("GET", "events")
                    r.timeoutInterval = .infinity
                    let (bytes, _) = try await Self.session.bytes(for: r)
                    for try await line in bytes.lines where line.hasPrefix("event: ") {
                        cont.yield(String(line.dropFirst(7)))
                    }
                    cont.finish()
                } catch { cont.finish(throwing: error) }
            }
            cont.onTermination = { _ in task.cancel() }
        }
    }
}

private struct AnyEncodable: Encodable {
    let value: Encodable
    init(_ v: Encodable) { value = v }
    func encode(to encoder: Encoder) throws { try value.encode(to: encoder) }
}
