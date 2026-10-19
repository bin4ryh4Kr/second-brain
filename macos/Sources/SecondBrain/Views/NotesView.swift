import SwiftUI

/// Note list + detail. Also used for "Research Feed" and "Ideas" with a
/// folder prefix.
struct NotesView: View {
    @Environment(AppState.self) private var state
    var prefix: String
    var title: String

    @State private var notes: [NoteSummary] = []
    @State private var hits: [Hit]?
    @State private var query = ""
    @State private var selection: String?
    @State private var folder = "All"
    @State private var showNew = false

    private var folders: [String] {
        ["All"] + Array(Set(notes.map(\.folder).filter { !$0.isEmpty })).sorted()
    }

    var body: some View {
        HSplitView {
            VStack(spacing: 0) {
                HStack {
                    let c = prefix.isEmpty ? Color(hex: 0x9AA8FF) : Neon.accent(for: String(prefix.dropLast()))
                    Text(title.uppercased()).font(Neon.mono(13, .heavy)).tracking(1.5).foregroundStyle(Neon.text)
                    Text("\(hits?.count ?? filtered.count)").font(Neon.mono(11, .bold)).foregroundStyle(c)
                        .padding(.horizontal, 6).padding(.vertical, 1).overlay(Chamfer(cut: 3).strokeBorder(c.opacity(0.5)))
                    Spacer()
                    Button { showNew = true } label: { Image(systemName: "plus") }.buttonStyle(SquareIconButton(color: c)).help("New note (⌘N)")
                }
                .padding(.horizontal, 14).padding(.top, 14).padding(.bottom, 6)
                if prefix.isEmpty && folders.count > 2 {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 6) {
                            ForEach(folders, id: \.self) { f in
                                let c = f == "All" ? Neon.cyan : Neon.accent(for: f)
                                Button(f == "All" ? "ALL" : f.uppercased()) { folder = f }
                                    .buttonStyle(.neon(c, filled: folder == f))
                            }
                        }
                        .padding(10)
                    }
                }
                ScrollView {
                    LazyVStack(spacing: 2) {
                        if let hits {
                            ForEach(hits) { h in
                                NoteListRow(title: h.title, detail: h.snippet.replacingOccurrences(of: "**", with: ""),
                                            folder: folderOf(h.path), selected: selection == h.path)
                                    .contentShape(Rectangle())
                                    .onTapGesture { selection = h.path }
                            }
                        } else {
                            ForEach(filtered) { n in
                                NoteListRow(title: n.title, detail: n.date.relative + (n.folder.isEmpty || !prefix.isEmpty ? "" : " · " + n.folder),
                                            folder: n.folder, selected: selection == n.path)
                                    .contentShape(Rectangle())
                                    .onTapGesture { selection = n.path }
                            }
                        }
                    }
                    .padding(8)
                }
                .overlay {
                    if hits?.isEmpty == true { ContentUnavailableView.search(text: query) }
                    else if hits == nil && filtered.isEmpty { ContentUnavailableView("Nothing here yet", systemImage: "tray") }
                }
            }
            .frame(minWidth: 260, idealWidth: 320, maxWidth: 440)
            .background(Neon.void.opacity(0.55))
            .overlay(alignment: .trailing) { Rectangle().fill(Neon.line).frame(width: 1) }

            Group {
                if let selection {
                    NoteDetail(path: selection, onDeleted: { self.selection = nil; Task { await load() } })
                        .id(selection)
                } else {
                    VStack(spacing: 12) {
                        IconTile(icon: "doc.text.magnifyingglass", color: Neon.cyan, size: 48)
                        Text("SELECT A NOTE").font(Neon.mono(13, .bold)).tracking(2).foregroundStyle(Neon.text)
                        Text("⌘K to search everything · ⌘N to write").font(Neon.mono(11)).foregroundStyle(Neon.dim)
                    }
                }
            }
            .frame(minWidth: 420, maxWidth: .infinity, maxHeight: .infinity)
        }
        .navigationTitle(title)
        .searchable(text: $query, prompt: "Search keywords or meaning")
        .onSubmit(of: .search) { Task { await search() } }
        .onChange(of: query) { if query.isEmpty { hits = nil } }
        .toolbar {
            ToolbarItem {
                Button { showNew = true } label: { Label("New note", systemImage: "plus") }
                    .keyboardShortcut("n")
            }
        }
        .sheet(isPresented: $showNew) {
            NewNoteSheet(folder: prefix.isEmpty ? "" : String(prefix.dropLast())) { path in
                Task { await load(); selection = path }
            }
        }
        .task(id: state.refreshTick) { await load() }
        .onAppear(perform: consumeOpenRequest)
        .onChange(of: state.openNotePath) { consumeOpenRequest() }
    }

    private var filtered: [NoteSummary] {
        folder == "All" ? notes : notes.filter { $0.folder == folder }
    }

    private func consumeOpenRequest() {
        if let p = state.openNotePath {
            selection = p
            state.openNotePath = nil
        }
    }

    private func load() async {
        do {
            notes = try await state.api.notes(prefix: prefix)
            // Open the newest note so the screen is never empty on arrival.
            if selection == nil, state.openNotePath == nil { selection = notes.first?.path }
        }
        catch { state.report(error) }
    }

    private func search() async {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { hits = nil; return }
        do {
            let all = try await state.api.search(q)
            hits = prefix.isEmpty ? all : all.filter { $0.path.hasPrefix(prefix) }
        } catch { state.report(error) }
    }
}

struct NoteDetail: View {
    @Environment(AppState.self) private var state
    var path: String
    var onDeleted: () -> Void

    @State private var resp: NoteResponse?
    @State private var editing = false
    @State private var draft = ""
    @State private var draftTitle = ""
    @State private var saving = false
    @State private var confirmDelete = false

    var body: some View {
        Group {
            if let resp {
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        if editing {
                            TextField("Title", text: $draftTitle).font(.system(size: 26, weight: .heavy)).textFieldStyle(.plain)
                                .foregroundStyle(Neon.text)
                            TextEditor(text: $draft)
                                .font(Neon.mono(13, .regular))
                                .foregroundStyle(Neon.text)
                                .frame(minHeight: 420)
                                .scrollContentBackground(.hidden)
                                .padding(10)
                                .background(Chamfer(cut: 10).fill(Neon.void.opacity(0.8)))
                                .overlay(Chamfer(cut: 10).strokeBorder(Neon.cyan.opacity(0.4), lineWidth: 1))
                        } else {
                            meta(resp.note)
                            MarkdownView(text: stripLeadingTitle(resp.note))
                        }
                        if !resp.backlinks.isEmpty {
                            VStack(alignment: .leading, spacing: 6) {
                                HUDLabel(text: "Linked from · \(resp.backlinks.count)", color: Neon.violet)
                                ForEach(resp.backlinks) { b in
                                    HoverRow(color: Neon.violet) { state.open(b.path) } content: {
                                        Image(systemName: "arrow.turn.up.left").foregroundStyle(Neon.violet)
                                        Text(b.title).foregroundStyle(Neon.text)
                                        Spacer()
                                    }
                                }
                            }
                            .neonPanel(Neon.violet, cut: 10, padding: 12)
                            .padding(.top, 10)
                        }
                    }
                    .padding(32)
                    .frame(maxWidth: 860, alignment: .leading)
                }
                .environment(\.openURL, OpenURLAction { url in
                    guard url.scheme == "brain" else { return .systemAction }
                    let name = url.path.removingPercentEncoding ?? url.path
                    Task {
                        if let p = try? await state.api.resolve(String(name.dropFirst())), !p.isEmpty { state.open(p) }
                        else { state.lastError = "No note named “\(name.dropFirst())” yet." }
                    }
                    return .handled
                })
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .toolbar {
            ToolbarItemGroup {
                if editing {
                    Button("Cancel") { editing = false }
                    Button(saving ? "Saving…" : "Save") { Task { await save() } }
                        .keyboardShortcut("s").disabled(saving)
                } else {
                    Button { startEditing() } label: { Label("Edit", systemImage: "pencil") }.keyboardShortcut("e")
                    Button(role: .destructive) { confirmDelete = true } label: { Label("Delete", systemImage: "trash") }
                }
            }
        }
        .confirmationDialog("Delete this note?", isPresented: $confirmDelete) {
            Button("Delete", role: .destructive) {
                state.perform {
                    try await state.api.delete(path)
                    await MainActor.run { onDeleted() }
                }
            }
        } message: { Text("The Markdown file will be removed from your vault.") }
        .task { await load() }
    }

    private func meta(_ n: Note) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HUDLabel(text: folderOf(n.path).isEmpty ? "note" : folderOf(n.path), color: Neon.accent(for: folderOf(n.path)))
            Text(n.title).font(.system(size: 28, weight: .heavy)).foregroundStyle(Neon.text).textSelection(.enabled)
            HStack(spacing: 8) {
                Text(n.path).font(Neon.mono(10)).foregroundStyle(Neon.faint)
                ForEach(n.tags ?? [], id: \.self) { t in
                    Text("#" + t).font(Neon.mono(10, .semibold)).foregroundStyle(Neon.accent(for: t))
                        .padding(.horizontal, 6).padding(.vertical, 2)
                        .overlay(Chamfer(cut: 3).strokeBorder(Neon.accent(for: t).opacity(0.5)))
                }
            }
            if let url = n.meta?["source_url"]?.string, let u = URL(string: url) {
                Link(destination: u) { Label(n.meta?["source"]?.string ?? url, systemImage: "link") }.font(.callout)
            }
        }
    }

    /// Agent notes repeat the title as "# Title"; don't show it twice.
    private func stripLeadingTitle(_ n: Note) -> String {
        let body = n.body.trimmingCharacters(in: .whitespacesAndNewlines)
        if body.hasPrefix("# " + n.title) {
            return String(body.dropFirst(("# " + n.title).count))
        }
        return body
    }

    private func load() async {
        do { resp = try await state.api.note(path) }
        catch { state.report(error) }
    }

    private func startEditing() {
        guard let n = resp?.note else { return }
        draft = n.body
        draftTitle = n.title
        editing = true
    }

    private func save() async {
        guard let n = resp?.note else { return }
        saving = true
        defer { saving = false }
        do {
            try await state.api.save(path: path, .init(title: draftTitle, tags: n.tags ?? [], body: draft, meta: n.meta))
            editing = false
            await load()
            await state.refresh()
        } catch { state.report(error) }
    }
}

struct NewNoteSheet: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    var folder: String
    var created: (String) -> Void
    @State private var title = ""
    @State private var body_ = ""
    @State private var dir = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("New note").font(.headline)
            TextField("Title", text: $title)
            TextField("Folder (optional, e.g. projects)", text: $dir)
            TextEditor(text: $body_).font(.system(.body, design: .monospaced)).frame(minHeight: 200)
                .scrollContentBackground(.hidden).padding(6)
                .background(Color(nsColor: .textBackgroundColor), in: RoundedRectangle(cornerRadius: 8))
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Create") { create() }.keyboardShortcut(.return, modifiers: .command)
                    .disabled(title.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
        .padding(20)
        .frame(width: 560)
        .onAppear { dir = folder }
    }

    private func create() {
        let safe = title.components(separatedBy: CharacterSet(charactersIn: "/\\:*?\"<>|#^[]")).joined(separator: " ")
            .trimmingCharacters(in: .whitespaces)
        let d = dir.trimmingCharacters(in: CharacterSet(charactersIn: "/ "))
        let path = (d.isEmpty ? "" : d + "/") + safe + ".md"
        state.perform {
            try await state.api.save(path: path, .init(title: title, tags: [], body: body_, meta: nil))
            await MainActor.run { created(path); dismiss() }
        }
    }
}

func folderOf(_ path: String) -> String { path.contains("/") ? String(path.split(separator: "/")[0]) : "" }

struct NoteListRow: View {
    var title: String
    var detail: String
    var folder: String
    var selected: Bool
    var body: some View {
        let c = Neon.accent(for: folder)
        HStack(spacing: 10) {
            Rectangle().fill(c).frame(width: 3).glow(c, radius: selected ? 3 : 0).opacity(selected ? 1 : 0.5)
            VStack(alignment: .leading, spacing: 3) {
                Text(title).font(.system(size: 13, weight: .semibold)).foregroundStyle(Neon.text).lineLimit(2)
                Text(detail).font(Neon.mono(10)).foregroundStyle(Neon.dim).lineLimit(2)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 6).padding(.trailing, 6)
        .background(Chamfer(cut: 6).fill(selected ? c.opacity(0.13) : .clear))
    }
}
