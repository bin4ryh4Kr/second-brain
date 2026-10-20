import SwiftUI

/// Design tokens. Every view takes its colours, type and shapes from here.
/// The colours come from the theme chosen on the brain server (GET
/// /api/themes), so one choice restyles the web, Mac and Android apps; the
/// defaults are the original "Neon Command" theme.
enum Neon {
    struct Palette: Equatable {
        var void = 0x05060B, base = 0x090B14, panel = 0x0E1120, raised = 0x151A2E, line = 0x23294A
        var cyan = 0x00E5FF, magenta = 0xFF2BD6, violet = 0x8B5CF6
        var lime = 0x3DFF8A, amber = 0xFFB020, red = 0xFF3B5C, blue = 0x3D7BFF
        var text = 0xE6ECFF, dim = 0x8A93B8, faint = 0x4A5278
        var dark = true, glow = true, chamfer = true
    }

    /// Set from the server's theme on the main thread; the root view is
    /// rebuilt when it changes.
    nonisolated(unsafe) static var palette = Palette()

    // Surfaces (darkest → lightest)
    static var void: Color { Color(hex: palette.void) }
    static var base: Color { Color(hex: palette.base) }
    static var panel: Color { Color(hex: palette.panel) }
    static var raised: Color { Color(hex: palette.raised) }
    static var line: Color { Color(hex: palette.line) }

    // Accents (named after the Neon theme's colours; other themes map their
    // primary, secondary, tertiary, success, warning, danger and info here)
    static var cyan: Color { Color(hex: palette.cyan) }
    static var magenta: Color { Color(hex: palette.magenta) }
    static var violet: Color { Color(hex: palette.violet) }
    static var lime: Color { Color(hex: palette.lime) }
    static var amber: Color { Color(hex: palette.amber) }
    static var red: Color { Color(hex: palette.red) }
    static var blue: Color { Color(hex: palette.blue) }

    // Text
    static var text: Color { Color(hex: palette.text) }
    static var dim: Color { Color(hex: palette.dim) }
    static var faint: Color { Color(hex: palette.faint) }

    static func mono(_ size: CGFloat, _ weight: Font.Weight = .medium) -> Font {
        .system(size: size, weight: weight, design: .monospaced)
    }
    static func display(_ size: CGFloat) -> Font { .system(size: size, weight: .heavy, design: .default) }

    /// Accent per section/folder so the same thing is always the same colour.
    static func accent(for folder: String) -> Color {
        switch folder {
        case "feed": cyan
        case "ideas": amber
        case "agents": violet
        case "inbox": lime
        case "reports": magenta
        case "chats": blue
        default: Color(hex: 0x9AA8FF)
        }
    }
}

extension Color {
    init(hex: Int, alpha: Double = 1) { self.init(hex: UInt32(truncatingIfNeeded: hex), alpha: alpha) }

    init(hex: UInt32, alpha: Double = 1) {
        self.init(.sRGB, red: Double((hex >> 16) & 0xFF) / 255, green: Double((hex >> 8) & 0xFF) / 255,
                  blue: Double(hex & 0xFF) / 255, opacity: alpha)
    }
}

/// Rectangle with the top-left and bottom-right corners cut at 45°.
struct Chamfer: Shape, InsettableShape {
    var cut: CGFloat = 12
    var inset: CGFloat = 0

    func path(in r: CGRect) -> Path {
        let r = r.insetBy(dx: inset, dy: inset)
        if !Neon.palette.chamfer {
            return RoundedRectangle(cornerRadius: min(cut * 0.8, 12), style: .continuous).path(in: r)
        }
        let c = min(cut, r.width / 3, r.height / 3)
        var p = Path()
        p.move(to: CGPoint(x: r.minX + c, y: r.minY))
        p.addLine(to: CGPoint(x: r.maxX, y: r.minY))
        p.addLine(to: CGPoint(x: r.maxX, y: r.maxY - c))
        p.addLine(to: CGPoint(x: r.maxX - c, y: r.maxY))
        p.addLine(to: CGPoint(x: r.minX, y: r.maxY))
        p.addLine(to: CGPoint(x: r.minX, y: r.minY + c))
        p.closeSubpath()
        return p
    }

    func inset(by amount: CGFloat) -> Chamfer { Chamfer(cut: cut, inset: inset + amount) }
}

/// Dark panel with a hairline neon edge and a corner accent tick.
struct NeonPanel: ViewModifier {
    var accent: Color = Neon.cyan
    var cut: CGFloat = 14
    var padding: CGFloat = 16

    func body(content: Content) -> some View {
        content
            .padding(padding)
            .background(
                Chamfer(cut: cut)
                    .fill(LinearGradient(colors: [Neon.panel, Neon.base], startPoint: .top, endPoint: .bottom))
            )
            .overlay(Chamfer(cut: cut).strokeBorder(accent.opacity(0.22), lineWidth: 1))
            .overlay(alignment: .topLeading) {
                // Bright tick along the cut corner — the "HUD" detail.
                if Neon.palette.chamfer {
                Path { p in
                    p.move(to: CGPoint(x: 0, y: cut + 10))
                    p.addLine(to: CGPoint(x: 0, y: cut))
                    p.addLine(to: CGPoint(x: cut, y: 0))
                    p.addLine(to: CGPoint(x: cut + 18, y: 0))
                }
                .stroke(accent, lineWidth: 2)
                .glow(accent, radius: 3)
                }
            }
    }
}

extension View {
    func neonPanel(_ accent: Color = Neon.cyan, cut: CGFloat = 14, padding: CGFloat = 16) -> some View {
        modifier(NeonPanel(accent: accent, cut: cut, padding: padding))
    }
    func glow(_ color: Color, radius: CGFloat = 6) -> some View {
        let on = Neon.palette.glow
        return shadow(color: on ? color.opacity(0.7) : .clear, radius: radius).shadow(color: on ? color.opacity(0.3) : .clear, radius: radius * 2.5)
    }
}

/// Monospace uppercase section label: "// RESEARCH FEED".
struct HUDLabel: View {
    var text: String
    var color: Color = Neon.dim
    var body: some View {
        Text("// " + text.uppercased())
            .font(Neon.mono(11, .semibold))
            .tracking(1.6)
            .foregroundStyle(color)
    }
}

/// Square icon tile in the accent colour, like the reference's nav icons.
struct IconTile: View {
    var icon: String
    var color: Color
    var size: CGFloat = 30
    var body: some View {
        Image(systemName: icon)
            .font(.system(size: size * 0.46, weight: .semibold))
            .foregroundStyle(Neon.void)
            .frame(width: size, height: size)
            .background(Chamfer(cut: size * 0.22).fill(color))
            .glow(color, radius: 3)
    }
}

/// Pulsing dot for live/online state.
struct Pulse: View {
    var color: Color
    @State private var on = false
    var body: some View {
        Circle().fill(color).frame(width: 8, height: 8)
            .overlay(Circle().stroke(color, lineWidth: 1).scaleEffect(on ? 2.4 : 1).opacity(on ? 0 : 0.9))
            .glow(color, radius: 3)
            .onAppear { withAnimation(.easeOut(duration: 1.4).repeatForever(autoreverses: false)) { on = true } }
    }
}

/// Faint grid + vignette backdrop for main content areas.
struct GridBackdrop: View {
    var body: some View {
        ZStack {
            Neon.base
            if Neon.palette.glow { grid }
        }
        .ignoresSafeArea()
    }

    private var grid: some View {
        ZStack {
            Canvas { ctx, size in
                let step: CGFloat = 32
                var grid = Path()
                var x: CGFloat = 0
                while x < size.width { grid.move(to: CGPoint(x: x, y: 0)); grid.addLine(to: CGPoint(x: x, y: size.height)); x += step }
                var y: CGFloat = 0
                while y < size.height { grid.move(to: CGPoint(x: 0, y: y)); grid.addLine(to: CGPoint(x: size.width, y: y)); y += step }
                ctx.stroke(grid, with: .color(Neon.cyan.opacity(0.035)), lineWidth: 1)
            }
            RadialGradient(colors: [Neon.violet.opacity(0.10), .clear], center: .topTrailing, startRadius: 0, endRadius: 700)
            RadialGradient(colors: [Neon.cyan.opacity(0.06), .clear], center: .bottomLeading, startRadius: 0, endRadius: 600)
        }
    }
}

extension Neon.Palette {
    /// Builds a palette from a server theme.
    init(_ t: ThemeInfo) {
        func c(_ key: String, _ def: Int) -> Int {
            guard let s = t.colors[key], s.hasPrefix("#"), let v = Int(s.dropFirst(), radix: 16) else { return def }
            return v
        }
        let d = Neon.Palette()
        self.init(void: c("void", d.void), base: c("base", d.base), panel: c("panel", d.panel), raised: c("raised", d.raised),
                  line: c("line", d.line), cyan: c("primary", d.cyan), magenta: c("secondary", d.magenta),
                  violet: c("tertiary", d.violet), lime: c("success", d.lime), amber: c("warning", d.amber),
                  red: c("danger", d.red), blue: c("info", d.blue), text: c("text", d.text), dim: c("dim", d.dim),
                  faint: c("faint", d.faint), dark: t.dark, glow: t.glow, chamfer: t.shape == "chamfer")
    }
}

/// Big chamfered action button with neon fill (hero actions).
struct NeonButtonStyle: ButtonStyle {
    var color: Color = Neon.cyan
    var filled = true
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(Neon.mono(12, .bold))
            .tracking(0.8)
            .textCase(.uppercase)
            .padding(.horizontal, 16).padding(.vertical, 10)
            .foregroundStyle(filled ? Neon.void : color)
            .background(Chamfer(cut: 8).fill(filled ? color : color.opacity(0.08)))
            .overlay(Chamfer(cut: 8).strokeBorder(color.opacity(filled ? 0 : 0.6), lineWidth: 1))
            .glow(color, radius: configuration.isPressed ? 2 : 5)
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
            .contentShape(Chamfer(cut: 8))
    }
}

extension ButtonStyle where Self == NeonButtonStyle {
    static func neon(_ color: Color = Neon.cyan, filled: Bool = true) -> NeonButtonStyle { NeonButtonStyle(color: color, filled: filled) }
}

/// Dark text field with a neon focus edge.
struct NeonField: ViewModifier {
    var focused: Bool
    func body(content: Content) -> some View {
        content
            .textFieldStyle(.plain)
            .font(.system(size: 14))
            .foregroundStyle(Neon.text)
            .padding(.horizontal, 12).padding(.vertical, 10)
            .background(Chamfer(cut: 7).fill(Neon.void.opacity(0.7)))
            .overlay(Chamfer(cut: 7).strokeBorder(focused ? Neon.cyan.opacity(0.8) : Neon.line, lineWidth: 1))
            .glow(focused ? Neon.cyan : .clear, radius: 3)
    }
}

extension View {
    func neonField(focused: Bool = false) -> some View { modifier(NeonField(focused: focused)) }
}
