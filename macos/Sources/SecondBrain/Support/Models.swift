import Foundation

// Mirrors the Go API types (server/internal/...). Keys arrive in snake_case
// and are converted by the decoder.

struct NoteSummary: Codable, Identifiable, Hashable {
    var path: String
    var title: String
    var tags: [String]?
    var modified: Int64
    var id: String { path }
    var date: Date { Date(timeIntervalSince1970: TimeInterval(modified)) }
    var folder: String { path.contains("/") ? String(path.split(separator: "/").first!) : "" }
}

struct Note: Codable, Hashable {
    var path: String
    var title: String
    var tags: [String]?
    var body: String
    var links: [String]?
    var meta: [String: JSONValue]?
}

struct NoteResponse: Codable {
    var note: Note
    var backlinks: [NoteSummary]
}

struct Hit: Codable, Identifiable, Hashable {
    var path: String
    var title: String
    var snippet: String
    var score: Double
    var id: String { path }
}

struct BrainTask: Codable, Identifiable, Hashable {
    var path: String
    var title: String
    var text: String
    var line: Int
    var id: String { path + "#" + text }
    /// Text with [[links]] shown as plain names.
    var display: String {
        text.replacing(/\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]+))?\]\]/) { m in String(m.2 ?? m.1) }
    }
}

struct AgentRun: Codable, Identifiable, Hashable {
    var id: Int64
    var agent: String
    var started: Int64
    var finished: Int64
    var status: String
    var message: String
    var outputs: [String]?
    var agentName: String { agent.replacingOccurrences(of: "agents/", with: "").replacingOccurrences(of: ".md", with: "") }
}

struct Stats: Codable, Hashable {
    var notes = 0
    var notesThisWeek = 0
    var inbox = 0
    var feedToday = 0
    var ideasThisWeek = 0
    var embeddedChunks = 0
    var pendingEmbeds = 0
    enum CodingKeys: String, CodingKey {
        case notes, inbox
        case notesThisWeek = "notes_this_week", feedToday = "feed_today", ideasThisWeek = "ideas_this_week"
        case embeddedChunks = "embedded_chunks", pendingEmbeds = "pending_embeds"
    }
}

struct AIStatus: Codable, Hashable {
    var ok: Bool
    var error: String?
    var url: String
    var chatModel: String
    var embedModel: String
    var visionModel: String?   // nil/"" = no model can see images yet
    var audio: Bool?           // server can transcribe voice memos
    var audioError: String?
    enum CodingKeys: String, CodingKey {
        case ok, error, url, audio
        case chatModel = "chat_model", embedModel = "embed_model", visionModel = "vision_model", audioError = "audio_error"
    }
}

struct ModelInfo: Codable, Hashable, Identifiable {
    var name: String
    var size: Int64
    var family: String?
    var parameterSize: String?
    var capabilities: [String]
    var id: String { name }
    func can(_ c: String) -> Bool { capabilities.contains(c) }
    var label: String {
        let gb = Double(size) / 1e9
        return gb > 0 ? "\(name)  ·  \(String(format: "%.1f", gb)) GB" : name
    }
    enum CodingKeys: String, CodingKey {
        case name, size, family, capabilities
        case parameterSize = "parameter_size"
    }
}

struct ModelsState: Codable {
    var chatModel: String
    var visionModel: String    // as chosen; "" = automatic
    var visionActive: String   // the model that will see images; "" = none
    var embedModel: String
    var models: [ModelInfo]
    enum CodingKeys: String, CodingKey {
        case models
        case chatModel = "chat_model", visionModel = "vision_model", visionActive = "vision_active", embedModel = "embed_model"
    }
}

/// A photo or recording sent with a capture. JSONEncoder writes Data as
/// base64, which is what the server expects.
struct Attachment: Codable, Hashable, Identifiable {
    var id = UUID()
    var name: String
    var type: String
    var data: Data
    var isImage: Bool { type.hasPrefix("image/") }
    enum CodingKeys: String, CodingKey { case name, type, data }
}

struct Dashboard: Codable {
    var stats: Stats
    var ai: AIStatus
    var feed: [NoteSummary]
    var ideas: [NoteSummary]
    var reports: [NoteSummary]
    var inbox: [NoteSummary]
    var recent: [NoteSummary]
    var tasks: [BrainTask]
    var runs: [AgentRun]
    var greeting: String
}

struct AgentInfo: Codable, Identifiable, Hashable {
    var name: String
    var path: String
    var kind: String?
    var enabled: Bool?
    var every: String?
    var sources: [String]?
    var maxItems: Int?
    var output: String?
    var query: String?
    var lookback: String?
    var instructions: String?
    var error: String?
    var lastRun: Int64
    var nextRun: Int64
    var running: Bool
    var queued: Bool? // waiting for another agent to finish (servers ≥ 0.2.1)
    var busy: Bool { running || queued == true }
    var id: String { path }
    enum CodingKeys: String, CodingKey {
        case name, path, kind, enabled, every, sources, output, query, lookback, instructions, error, running, queued
        case maxItems = "max_items", lastRun = "last_run", nextRun = "next_run"
    }
}

struct GraphData: Codable {
    struct Node: Codable, Hashable { var id: String; var title: String; var group: String; var links: Int }
    struct Edge: Codable, Hashable { var source: String; var target: String }
    var nodes: [Node]
    var edges: [Edge]
}

struct Source: Codable, Hashable, Identifiable {
    var path: String
    var title: String
    var id: String { path }
}

struct ChatEvent: Codable {
    var delta: String?
    var done: Bool?
    var answer: String?
    var sources: [Source]?
    var error: String?
    var saved: String?
}

struct ChatMessage: Identifiable, Hashable {
    let id = UUID()
    var role: String // user | assistant
    var content: String
    var sources: [Source] = []
    var images: [Data] = [] // JPEG, already downscaled
}

/// Minimal JSON value so arbitrary frontmatter round-trips untouched.
enum JSONValue: Codable, Hashable {
    case string(String), number(Double), bool(Bool), array([JSONValue]), object([String: JSONValue]), null

    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let n = try? c.decode(Double.self) { self = .number(n) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else if let a = try? c.decode([JSONValue].self) { self = .array(a) }
        else { self = .object(try c.decode([String: JSONValue].self)) }
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .string(let s): try c.encode(s)
        case .number(let n):
            if n == n.rounded(), abs(n) < 1e15 { try c.encode(Int64(n)) } else { try c.encode(n) }
        case .bool(let b): try c.encode(b)
        case .array(let a): try c.encode(a)
        case .object(let o): try c.encode(o)
        case .null: try c.encodeNil()
        }
    }

    var string: String? {
        switch self {
        case .string(let s): return s
        case .number(let n): return n == n.rounded() ? String(Int64(n)) : String(n)
        case .bool(let b): return String(b)
        default: return nil
        }
    }
}

extension Date {
    var relative: String {
        let f = RelativeDateTimeFormatter()
        f.unitsStyle = .abbreviated
        return f.localizedString(for: self, relativeTo: Date())
    }
}

func relative(_ unix: Int64) -> String {
    unix == 0 ? "never" : Date(timeIntervalSince1970: TimeInterval(unix)).relative
}

// MARK: 0.3: themes and inbox triage

struct ThemeInfo: Codable, Identifiable, Hashable {
    var id: String
    var name: String
    var dark: Bool
    var glow: Bool
    var shape: String
    var colors: [String: String]
}

struct ThemesResponse: Codable {
    var current: String
    var themes: [ThemeInfo]
}

struct Suggestion: Codable, Hashable {
    var folder: String
    var tags: [String]?
    var title: String?
}

struct InboxItem: Codable, Identifiable, Hashable {
    var path: String
    var title: String
    var preview: String
    var modified: Int64
    var suggestion: Suggestion?
    var pending: Bool
    var id: String { path }
}

struct InboxResponse: Codable {
    var items: [InboxItem]
    var folders: [String]
}
