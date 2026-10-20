import SwiftUI

/// Captures waiting to be sorted. The server suggests a folder and tags for
/// each one; File accepts it, or the suggestion can be changed first.
struct InboxView: View {
    @Environment(AppState.self) private var state
    @State private var data: InboxResponse?
    @State private var editing: InboxItem?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HStack {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Inbox").font(Neon.display(26)).foregroundStyle(Neon.text)
                        Text("The AI suggests where each capture belongs. File accepts it.")
                            .font(.callout).foregroundStyle(Neon.dim)
                    }
                    Spacer()
                    let waiting = data?.items.filter { $0.suggestion == nil && !$0.pending }.count ?? 0
                    if waiting > 0 {
                        Button("Suggest (\(waiting))") { state.perform { try await state.api.suggestAll() } }
                            .buttonStyle(.neon(Neon.violet, filled: false))
                    }
                }
                if let data {
                    if data.items.isEmpty {
                        VStack(spacing: 8) {
                            Image(systemName: "checkmark.seal").font(.system(size: 34)).foregroundStyle(Neon.lime)
                            Text("Inbox zero").font(.headline).foregroundStyle(Neon.text)
                        }
                        .frame(maxWidth: .infinity).padding(40).neonPanel(Neon.lime)
                    }
                    ForEach(data.items) { row($0) }
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(40)
                }
            }
            .padding(28)
            .frame(maxWidth: 900, alignment: .leading)
        }
        .task(id: state.refreshTick) { await load() }
        .sheet(item: $editing) { item in
            FileSheet(item: item, folders: data?.folders ?? []) { s in file(item, s) }
        }
    }

    private func row(_ it: InboxItem) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Button { state.open(it.path) } label: {
                    Text(it.title).font(.system(size: 15, weight: .semibold)).foregroundStyle(Neon.text).lineLimit(1)
                }.buttonStyle(.plain)
                Spacer()
                Text(Date(timeIntervalSince1970: TimeInterval(it.modified)), style: .relative)
                    .font(Neon.mono(10)).foregroundStyle(Neon.faint)
            }
            if !it.preview.isEmpty {
                Text(it.preview).font(.callout).foregroundStyle(Neon.dim).lineLimit(2)
            }
            HStack(spacing: 8) {
                if let s = it.suggestion {
                    Button { file(it, s) } label: { Label("File in \(s.folder)", systemImage: "folder") }
                        .buttonStyle(.neon(Neon.lime))
                    ForEach(s.tags ?? [], id: \.self) { t in
                        Text("#" + t).font(Neon.mono(11)).foregroundStyle(Neon.dim)
                    }
                } else {
                    ProgressView().controlSize(.small)
                    Text(it.pending ? "Reading attachments…" : "Waiting for a suggestion")
                        .font(Neon.mono(11)).foregroundStyle(Neon.amber)
                }
                Spacer()
                Button(it.suggestion == nil ? "File…" : "Change") { editing = it }.buttonStyle(.neon(Neon.cyan, filled: false))
            }
        }
        .neonPanel(it.suggestion == nil ? Neon.amber : Neon.lime)
    }

    private func load() async {
        do { data = try await state.api.inbox() } catch { state.report(error) }
    }

    private func file(_ it: InboxItem, _ s: Suggestion) {
        state.perform {
            try await state.api.file(it.path, folder: s.folder, tags: s.tags ?? [], title: s.title ?? it.title)
            await load()
        }
    }
}

private struct FileSheet: View {
    var item: InboxItem
    var folders: [String]
    var onFile: (Suggestion) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var folder = ""
    @State private var tags = ""
    @State private var title = ""

    var body: some View {
        Form {
            Section("File “\(item.title)”") {
                TextField("Folder", text: $folder)
                if !folders.isEmpty {
                    Picker("Existing folders", selection: $folder) {
                        Text("—").tag("")
                        ForEach(folders, id: \.self) { Text($0).tag($0) }
                    }
                }
                TextField("Tags (comma separated)", text: $tags)
                TextField("Title", text: $title)
            }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                Button("File") {
                    onFile(Suggestion(folder: folder, tags: tags.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }, title: title))
                    dismiss()
                }
                .keyboardShortcut(.defaultAction)
                .disabled(folder.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
        .formStyle(.grouped)
        .frame(width: 460)
        .onAppear {
            folder = item.suggestion?.folder ?? ""
            tags = (item.suggestion?.tags ?? []).joined(separator: ", ")
            title = item.suggestion?.title ?? item.title
        }
    }
}
