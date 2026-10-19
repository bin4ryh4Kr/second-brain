import SwiftUI

/// Force-directed "galaxy" of notes and their [[links]]. Simulation runs on a
/// timer for a few seconds after load, then settles to save CPU.
struct GraphView: View {
    @Environment(AppState.self) private var state
    @State private var sim = GraphSim()
    @State private var hovered: String?
    @State private var offset: CGSize = .zero
    @State private var dragStart: CGSize = .zero
    @State private var scale: CGFloat = 1
    @State private var showOrphans = true

    var body: some View {
        GeometryReader { geo in
            TimelineView(.animation(paused: sim.settled)) { _ in
                Canvas { ctx, size in
                    sim.step()
                    let center = CGPoint(x: size.width / 2 + offset.width, y: size.height / 2 + offset.height)
                    func pt(_ i: Int) -> CGPoint {
                        CGPoint(x: center.x + sim.pos[i].x * scale, y: center.y + sim.pos[i].y * scale)
                    }
                    let focus = hovered.flatMap { sim.index[$0] }
                    for (a, b) in sim.edges {
                        if !showOrphans && (sim.degree[a] == 0 || sim.degree[b] == 0) { continue }
                        var path = Path()
                        path.move(to: pt(a))
                        path.addLine(to: pt(b))
                        let lit = focus != nil && (a == focus || b == focus)
                        ctx.stroke(path, with: .color(lit ? Neon.cyan : Neon.cyan.opacity(0.14)), lineWidth: lit ? 1.6 : 0.7)
                    }
                    for (i, n) in sim.nodes.enumerated() {
                        if !showOrphans && sim.degree[i] == 0 { continue }
                        let r = 3 + min(10, CGFloat(n.links)) * 0.9
                        let p = pt(i)
                        let rect = CGRect(x: p.x - r, y: p.y - r, width: r * 2, height: r * 2)
                        let c = color(n.group)
                        ctx.fill(Path(ellipseIn: rect.insetBy(dx: -r * 0.9, dy: -r * 0.9)), with: .color(c.opacity(i == focus ? 0.28 : 0.10)))
                        ctx.fill(Path(ellipseIn: rect), with: .color(c.opacity(i == focus ? 1 : 0.9)))
                        if n.links >= 3 || i == focus || scale > 1.6 {
                            ctx.draw(Text(n.title).font(Neon.mono(9)).foregroundStyle(i == focus ? Neon.text : Neon.dim),
                                     at: CGPoint(x: p.x, y: p.y + r + 7))
                        }
                    }
                }
            }
            .contentShape(Rectangle())
            .onContinuousHover { phase in
                if case .active(let loc) = phase { hovered = nearest(loc, in: geo.size) } else { hovered = nil }
            }
            .gesture(DragGesture()
                .onChanged { offset = CGSize(width: dragStart.width + $0.translation.width, height: dragStart.height + $0.translation.height) }
                .onEnded { _ in dragStart = offset })
            .gesture(MagnifyGesture().onChanged { scale = max(0.3, min(4, $0.magnification)) })
            .onTapGesture { if let h = hovered { state.open(h) } }
            .overlay(alignment: .topLeading) { legend }
        }
        .navigationTitle("Graph")
        .toolbar {
            ToolbarItemGroup {
                Toggle("Show unlinked notes", isOn: $showOrphans)
                Button { scale = max(0.3, scale / 1.25) } label: { Image(systemName: "minus.magnifyingglass") }
                Button { scale = min(4, scale * 1.25) } label: { Image(systemName: "plus.magnifyingglass") }
                Button { offset = .zero; dragStart = .zero; scale = 1; sim.kick() } label: { Image(systemName: "arrow.counterclockwise") }
            }
        }
        .task(id: state.refreshTick) {
            if let g = try? await state.api.graph() { sim.load(g) }
        }
    }

    private var legend: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(Set(sim.nodes.map(\.group))).sorted(), id: \.self) { g in
                HStack(spacing: 6) {
                    Circle().fill(color(g)).frame(width: 8, height: 8)
                    Text((g.isEmpty ? "root" : g).uppercased()).font(Neon.mono(10, .semibold)).foregroundStyle(Neon.text)
                }
            }
            if let h = hovered, let i = sim.index[h] {
                Divider()
                Text(sim.nodes[i].title).font(.system(size: 12, weight: .bold)).foregroundStyle(Neon.text)
                Text("click to open").font(Neon.mono(9)).foregroundStyle(Neon.dim)
            }
        }
        .neonPanel(Neon.lime, cut: 10, padding: 12)
        .padding(14)
    }

    private func nearest(_ loc: CGPoint, in size: CGSize) -> String? {
        let cx = size.width / 2 + offset.width, cy = size.height / 2 + offset.height
        var best: (Int, CGFloat)?
        for i in sim.nodes.indices {
            let dx = cx + sim.pos[i].x * scale - loc.x, dy = cy + sim.pos[i].y * scale - loc.y
            let d = dx * dx + dy * dy
            if d < 200, best == nil || d < best!.1 { best = (i, d) }
        }
        return best.map { sim.nodes[$0.0].id }
    }

    private func color(_ group: String) -> Color { Neon.accent(for: group) }
}

@Observable
final class GraphSim {
    var nodes: [GraphData.Node] = []
    var pos: [CGPoint] = []
    var vel: [CGVector] = []
    var edges: [(Int, Int)] = []
    var degree: [Int] = []
    var index: [String: Int] = [:]
    var settled = true
    private var energyTicks = 0

    func load(_ g: GraphData) {
        let old = Dictionary(uniqueKeysWithValues: zip(nodes.map(\.id), pos))
        nodes = g.nodes
        index = Dictionary(uniqueKeysWithValues: nodes.enumerated().map { ($1.id, $0) })
        pos = nodes.map { old[$0.id] ?? CGPoint(x: .random(in: -200...200), y: .random(in: -200...200)) }
        vel = Array(repeating: .zero, count: nodes.count)
        edges = g.edges.compactMap { e in
            guard let a = index[e.source], let b = index[e.target] else { return nil }
            return (a, b)
        }
        degree = Array(repeating: 0, count: nodes.count)
        for (a, b) in edges { degree[a] += 1; degree[b] += 1 }
        kick()
    }

    func kick() { settled = false; energyTicks = 0 }

    func step() {
        guard !settled, !nodes.isEmpty else { return }
        let n = nodes.count
        var force = Array(repeating: CGVector.zero, count: n)
        // Repulsion (O(n²) is fine for a few hundred notes).
        for i in 0..<n {
            for j in (i + 1)..<n {
                var dx = pos[i].x - pos[j].x, dy = pos[i].y - pos[j].y
                var d2 = dx * dx + dy * dy
                if d2 < 0.01 { dx = .random(in: -1...1); dy = .random(in: -1...1); d2 = 1 }
                let f = 5200 / d2
                let d = sqrt(d2)
                force[i].dx += dx / d * f; force[i].dy += dy / d * f
                force[j].dx -= dx / d * f; force[j].dy -= dy / d * f
            }
        }
        // Springs along links.
        for (a, b) in edges {
            let dx = pos[b].x - pos[a].x, dy = pos[b].y - pos[a].y
            let d = max(1, sqrt(dx * dx + dy * dy))
            let f = (d - 130) * 0.035
            force[a].dx += dx / d * f; force[a].dy += dy / d * f
            force[b].dx -= dx / d * f; force[b].dy -= dy / d * f
        }
        var energy: CGFloat = 0
        for i in 0..<n {
            // Gravity to the centre keeps unlinked notes from drifting away.
            force[i].dx -= pos[i].x * 0.006
            force[i].dy -= pos[i].y * 0.006
            vel[i].dx = (vel[i].dx + force[i].dx) * 0.82
            vel[i].dy = (vel[i].dy + force[i].dy) * 0.82
            let speed = sqrt(vel[i].dx * vel[i].dx + vel[i].dy * vel[i].dy)
            if speed > 20 { vel[i].dx *= 20 / speed; vel[i].dy *= 20 / speed }
            pos[i].x += vel[i].dx
            pos[i].y += vel[i].dy
            energy += speed
        }
        energyTicks += 1
        if (energy / CGFloat(n) < 0.05 && energyTicks > 60) || energyTicks > 900 { settled = true }
    }
}
