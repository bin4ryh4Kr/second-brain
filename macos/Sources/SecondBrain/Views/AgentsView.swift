import SwiftUI

struct AgentsView: View {
    @Environment(AppState.self) private var state
    @State private var selection: String?
    @State private var creating = false

    var body: some View {
        HSplitView {
            ScrollView {
                VStack(alignment: .leading, spacing: 6) {
                    HUDLabel(text: "Agents · \(state.agents.count)", color: Neon.violet).padding(.horizontal, 6).padding(.bottom, 4)
                    ForEach(state.agents) { a in
                        AgentCard(agent: a, selected: selection == a.path).onTapGesture { selection = a.path }
                    }
                    Button { creating = true } label: { Label("New agent", systemImage: "plus") }
                        .buttonStyle(.neon(Neon.violet, filled: false)).padding(.top, 6)
                }
                .padding(12)
            }
            .frame(minWidth: 270, idealWidth: 310, maxWidth: 400)
            .background(Neon.void.opacity(0.55))
            .overlay(alignment: .trailing) { Rectangle().fill(Neon.line).frame(width: 1) }

            Group {
                if let a = state.agents.first(where: { $0.path == selection }) {
                    // Keyed by path only: a finished run must not rebuild the
                    // editor, which would throw away unsaved edits.
                    AgentEditor(agent: a).id(a.path)
                } else {
                    VStack(spacing: 14) {
                        IconTile(icon: "cpu", color: Neon.violet, size: 52)
                        Text("AUTOMATION AGENTS").font(Neon.mono(14, .heavy)).tracking(2).foregroundStyle(Neon.text)
                        Text("Agents run on a schedule with your local AI and write into your brain.\nRESEARCH reads feeds · MUSE proposes ideas · PROMPT runs any instructions.")
                            .multilineTextAlignment(.center).font(Neon.mono(11)).foregroundStyle(Neon.dim)
                        Button { creating = true } label: { Label("New agent", systemImage: "plus") }.buttonStyle(.neon(Neon.violet))
                    }
                }
            }
            .frame(minWidth: 460, maxWidth: .infinity, maxHeight: .infinity)
        }
        .navigationTitle("")
        .toolbar {
            ToolbarItem { Button { creating = true } label: { Label("New agent", systemImage: "plus") } }
        }
        .sheet(isPresented: $creating) { NewAgentSheet { selection = $0 } }
        .task {
            await state.refresh()
            if selection == nil { selection = state.agents.first?.path }
        }
        .task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(5))
                if state.agents.contains(where: \.busy) { await state.refresh() }
            }
        }
    }

    private func icon(_ kind: String?) -> String {
        switch kind {
        case "research": "antenna.radiowaves.left.and.right"
        case "muse": "lightbulb"
        default: "text.badge.star"
        }
    }
}

struct AgentEditor: View {
    @Environment(AppState.self) private var state
    var agent: AgentInfo

    @State private var kind = "research"
    @State private var enabled = true
    @State private var every = "6h"
    @State private var sources = ""
    @State private var maxItems = 5
    @State private var output = ""
    @State private var query = ""
    @State private var lookback = "7d"
    @State private var instructions = ""
    @State private var runs: [AgentRun] = []
    @State private var dirty = false
    @State private var saving = false

    var body: some View {
        Form {
            Section {
                HStack {
                    IconTile(icon: agentIcon(agent.kind), color: agentColor(agent.kind), size: 40)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(agent.name.uppercased()).font(Neon.display(22)).tracking(1).foregroundStyle(Neon.text)
                        Text(agent.path).font(Neon.mono(10)).foregroundStyle(Neon.faint)
                    }
                    Spacer()
                    Button {
                        Task {
                            // Run what's on screen, not the last saved version.
                            if dirty { await save() }
                            guard !dirty else { return } // save failed; the error is shown
                            state.perform { try await state.api.runAgent(agent.path) }
                        }
                    } label: { Label(agent.running ? "Running…" : agent.queued == true ? "Queued…" : dirty ? "Save & run" : "Run now", systemImage: "bolt.fill") }
                        .buttonStyle(.neon(agentColor(agent.kind)))
                        .disabled(agent.busy || saving || (agent.error != nil && !dirty))
                }
                if let e = agent.error { Label(e, systemImage: "exclamationmark.triangle").foregroundStyle(.red) }
            }
            Section("Schedule") {
                Picker("Kind", selection: $kind) {
                    Text("Research — read feeds").tag("research")
                    Text("Muse — propose ideas").tag("muse")
                    Text("Prompt — custom instructions").tag("prompt")
                }
                Toggle("Enabled", isOn: $enabled)
                TextField("Every", text: $every, prompt: Text("30m, 2h, daily, weekly"))
                TextField("Output folder", text: $output, prompt: Text(kind == "research" ? "feed" : kind == "muse" ? "ideas" : "reports"))
            }
            if kind == "research" {
                Section {
                    TextEditor(text: $sources).font(Neon.mono(11, .regular)).foregroundStyle(Neon.cyan)
                        .scrollContentBackground(.hidden).padding(6).frame(minHeight: 90)
                        .background(Chamfer(cut: 6).fill(Neon.void.opacity(0.85)))
                    Stepper("Max new items per run: \(maxItems)", value: $maxItems, in: 1...20)
                } header: { Text("Sources") } footer: {
                    Text("One RSS/Atom URL per line. Blogs, YouTube channels, subreddits (/.rss) and newsletters usually have one.")
                }
            } else {
                Section("Context") {
                    TextField("Look back", text: $lookback, prompt: Text("7d"))
                    if kind == "prompt" {
                        TextField("Search query for context", text: $query, prompt: Text("defaults to the instructions"))
                    }
                    if kind == "muse" { Stepper("Ideas per run: \(maxItems)", value: $maxItems, in: 3...8) }
                }
            }
            Section {
                TextEditor(text: $instructions)
                    .font(Neon.mono(12, .regular)).foregroundStyle(Neon.text)
                    .scrollContentBackground(.hidden)
                    .padding(8)
                    .frame(minHeight: 170)
                    .background(Chamfer(cut: 8).fill(Neon.void.opacity(0.85)))
                    .overlay(Chamfer(cut: 8).strokeBorder(agentColor(kind).opacity(0.45)))
            } header: { Text("Instructions") } footer: {
                Text("Tell the agent about your company, audience and what you want. This is the note's body.")
            }
            Section("Recent runs") {
                if runs.isEmpty { Text("Never run").foregroundStyle(.secondary) }
                ForEach(runs) { r in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            StatusDot(status: r.status)
                            Text(r.message.isEmpty ? r.status : r.message).lineLimit(3)
                            Spacer()
                            Text(relative(r.started)).font(.caption).foregroundStyle(.secondary)
                        }
                        ForEach(r.outputs ?? [], id: \.self) { p in
                            Button(p) { state.open(p) }.buttonStyle(.link).font(.caption)
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
        .onChange(of: [kind, every, sources, output, query, lookback, instructions]) { dirty = true }
        .onChange(of: enabled) { dirty = true }
        .onChange(of: maxItems) { dirty = true }
        .toolbar {
            ToolbarItem {
                Button(saving ? "Saving…" : "Save agent") { Task { await save() } }
                    .disabled(!dirty || saving).keyboardShortcut("s")
            }
        }
        .task {
            load()
            runs = (try? await state.api.runs(agent: agent.path)) ?? []
            dirty = false
        }
        .onChange(of: agent.lastRun) {
            // A run finished: show it, and pick up server-side changes unless
            // the user is in the middle of editing.
            let editing = dirty
            if !editing { load() }
            Task {
                runs = (try? await state.api.runs(agent: agent.path)) ?? []
                if !editing { dirty = false }
            }
        }
        .onDisappear {
            // Switching agents or leaving the screen keeps what was typed.
            if dirty { Task { await save() } }
        }
    }

    private func load() {
        kind = agent.kind ?? "research"
        enabled = agent.enabled ?? true
        every = agent.every ?? "6h"
        sources = (agent.sources ?? []).joined(separator: "\n")
        maxItems = agent.maxItems ?? 5
        output = agent.output ?? ""
        query = agent.query ?? ""
        lookback = agent.lookback ?? "7d"
        instructions = agent.instructions ?? ""
    }

    private func save() async {
        saving = true
        defer { saving = false }
        var meta: [String: JSONValue] = [
            "kind": .string(kind), "enabled": .bool(enabled), "every": .string(every),
            "max_items": .number(Double(maxItems)), "lookback": .string(lookback),
        ]
        if !output.isEmpty { meta["output"] = .string(output) }
        if !query.isEmpty { meta["query"] = .string(query) }
        let srcs = sources.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        if !srcs.isEmpty { meta["sources"] = .array(srcs.map { .string($0) }) }
        do {
            try await state.api.save(path: agent.path, .init(title: agent.name, tags: ["agent"], body: instructions, meta: meta))
            dirty = false
            await state.refresh()
        } catch { state.report(error) }
    }
}

struct NewAgentSheet: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    var created: (String) -> Void
    @State private var name = ""
    @State private var kind = "prompt"
    @State private var instructions = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("New agent").font(.headline)
            TextField("Name (e.g. Competitor Watch)", text: $name)
            Picker("Kind", selection: $kind) {
                Text("Prompt — run instructions over my notes").tag("prompt")
                Text("Research — summarize RSS feeds").tag("research")
                Text("Muse — propose ideas").tag("muse")
            }
            Text("Instructions").font(.subheadline)
            TextEditor(text: $instructions).frame(minHeight: 140).scrollContentBackground(.hidden).padding(6)
                .background(Color(nsColor: .textBackgroundColor), in: RoundedRectangle(cornerRadius: 8))
            if kind == "research" {
                Text("You'll add feed URLs after creating it.").font(.caption).foregroundStyle(.secondary)
            }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Create") { create() }.disabled(name.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
        .padding(20)
        .frame(width: 520)
    }

    private func create() {
        let safe = name.components(separatedBy: CharacterSet(charactersIn: "/\\:*?\"<>|#^[]")).joined(separator: " ")
            .trimmingCharacters(in: .whitespaces)
        let path = "agents/\(safe).md"
        // A new research agent starts disabled until it has sources.
        var meta: [String: JSONValue] = ["kind": .string(kind), "every": .string(kind == "research" ? "2h" : "daily"),
                                         "enabled": .bool(kind != "research")]
        if kind == "research" { meta["sources"] = .array([.string("https://hnrss.org/frontpage?points=200")]) }
        state.perform {
            try await state.api.save(path: path, .init(title: name, tags: ["agent"], body: instructions, meta: meta))
            await MainActor.run { created(path); dismiss() }
        }
    }
}

func agentColor(_ kind: String?) -> Color {
    switch kind { case "research": Neon.cyan; case "muse": Neon.amber; default: Neon.magenta }
}

func agentIcon(_ kind: String?) -> String {
    switch kind { case "research": "antenna.radiowaves.left.and.right"; case "muse": "lightbulb.fill"; default: "text.badge.star" }
}

struct AgentCard: View {
    var agent: AgentInfo
    var selected: Bool
    @State private var hover = false
    var body: some View {
        let c = agent.error != nil ? Neon.red : agentColor(agent.kind)
        HStack(spacing: 12) {
            IconTile(icon: agentIcon(agent.kind), color: c, size: 34)
            VStack(alignment: .leading, spacing: 3) {
                HStack {
                    Text(agent.name).font(.system(size: 14, weight: .bold)).foregroundStyle(Neon.text)
                    Text((agent.kind ?? "?").uppercased()).font(Neon.mono(8.5, .bold)).foregroundStyle(c.opacity(0.9))
                        .padding(.horizontal, 4).padding(.vertical, 1).overlay(Chamfer(cut: 2).strokeBorder(c.opacity(0.5)))
                }
                Group {
                    if let e = agent.error { Text(e).foregroundStyle(Neon.red) }
                    else if agent.running { Text("RUNNING…").foregroundStyle(Neon.lime) }
                    else if agent.queued == true { Text("QUEUED · waits for the running agent").foregroundStyle(Neon.amber) }
                    else if agent.enabled == false { Text("PAUSED").foregroundStyle(Neon.faint) }
                    else { Text("every \(agent.every ?? "?") · last \(relative(agent.lastRun))") }
                }
                .font(Neon.mono(10)).foregroundStyle(Neon.dim).lineLimit(2)
            }
            Spacer()
            if agent.running { Pulse(color: Neon.lime) }
            else if agent.enabled != false && agent.error == nil { Circle().fill(Neon.lime.opacity(0.6)).frame(width: 6, height: 6) }
        }
        .padding(10)
        .background(Chamfer(cut: 9).fill(selected ? c.opacity(0.13) : hover ? Neon.raised.opacity(0.7) : Neon.panel.opacity(0.7)))
        .overlay(Chamfer(cut: 9).strokeBorder(selected ? c.opacity(0.7) : Neon.line, lineWidth: 1))
        .glow(selected ? c : .clear, radius: 3)
        .contentShape(Rectangle())
        .onHover { hover = $0 }
    }
}
