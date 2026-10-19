import SwiftUI

/// Lightweight Markdown renderer: headings, lists, checkboxes, quotes, code
/// blocks, rules and inline styles. [[Wikilinks]] become clickable via the
/// `brain://note/<name>` URL scheme, handled by the OpenURLAction in NoteDetail.
struct MarkdownView: View {
    var text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                render(block)
            }
        }
        .textSelection(.enabled)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private enum Block {
        case heading(Int, String), bullet(Int, String), task(Bool, String), quote(String)
        case code(String), rule, para(String), blank, embed(String)
    }

    private var blocks: [Block] {
        var out: [Block] = []
        var inCode = false
        var code: [String] = []
        for raw in text.components(separatedBy: "\n") {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("```") {
                if inCode { out.append(.code(code.joined(separator: "\n"))); code = [] }
                inCode.toggle()
                continue
            }
            if inCode { code.append(raw); continue }
            let indent = raw.prefix { $0 == " " || $0 == "\t" }.count / 2
            if line.isEmpty { out.append(.blank) }
            else if line == "---" || line == "***" { out.append(.rule) }
            // ![[attachments/photo.jpg]] (Obsidian embed). A bare file name is
            // looked up in attachments/, where Obsidian users usually keep them.
            else if let m = line.firstMatch(of: /^!\[\[([^\]|]+)(?:\|[^\]]*)?\]\]$/), !String(m.1).hasSuffix(".md") {
                let target = String(m.1).trimmingCharacters(in: .whitespaces)
                out.append(.embed(target.contains("/") ? target : "attachments/" + target))
            }
            else if let m = line.firstMatch(of: /^(#{1,6})\s+(.*)$/) { out.append(.heading(m.1.count, String(m.2))) }
            else if let m = line.firstMatch(of: /^[-*]\s+\[([ xX])\]\s+(.*)$/) { out.append(.task(m.1 != " ", String(m.2))) }
            else if let m = line.firstMatch(of: /^(?:[-*+]|\d+[.)])\s+(.*)$/) {
                let marker = line.first!.isNumber ? String(line.prefix { $0 != " " }) + " " : "• "
                out.append(.bullet(indent, marker + String(m.1)))
            }
            else if line.hasPrefix(">") { out.append(.quote(String(line.dropFirst()).trimmingCharacters(in: .whitespaces))) }
            else { out.append(.para(line)) }
        }
        if inCode { out.append(.code(code.joined(separator: "\n"))) }
        return out
    }

    @ViewBuilder
    private func render(_ b: Block) -> some View {
        switch b {
        case .heading(let level, let s):
            Text(inline(s))
                .font(level == 1 ? .system(size: 22, weight: .heavy) : level == 2 ? .system(size: 17, weight: .bold) : .system(size: 14, weight: .bold))
                .foregroundStyle(level <= 2 ? Neon.cyan : Neon.text)
                .tracking(level <= 2 ? 0.5 : 0)
                .padding(.top, level <= 2 ? 10 : 4)
        case .bullet(let indent, let s):
            Text(inline(s)).foregroundStyle(Neon.text).padding(.leading, CGFloat(indent) * 16 + 4)
        case .task(let done, let s):
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: done ? "checkmark.square.fill" : "square").foregroundStyle(done ? Neon.lime : Neon.amber)
                Text(inline(s)).strikethrough(done).foregroundStyle(done ? Neon.faint : Neon.text)
            }
        case .quote(let s):
            Text(inline(s)).italic().foregroundStyle(Neon.dim)
                .padding(.leading, 12)
                .overlay(alignment: .leading) { Rectangle().fill(Neon.magenta).frame(width: 2).glow(Neon.magenta, radius: 2) }
        case .code(let s):
            Text(s).font(Neon.mono(12, .regular)).foregroundStyle(Neon.lime)
                .padding(12).frame(maxWidth: .infinity, alignment: .leading)
                .background(Chamfer(cut: 6).fill(Neon.void))
                .overlay(Chamfer(cut: 6).strokeBorder(Neon.line))
        case .rule:
            Rectangle().fill(LinearGradient(colors: [Neon.cyan.opacity(0.5), .clear], startPoint: .leading, endPoint: .trailing))
                .frame(height: 1).padding(.vertical, 6)
        case .para(let s):
            Text(inline(s)).foregroundStyle(Neon.text).lineSpacing(3)
        case .blank:
            Spacer().frame(height: 2)
        case .embed(let path):
            VaultAttachment(path: path).padding(.vertical, 4)
        }
    }

    private func inline(_ s: String) -> AttributedString {
        // [[Target|Alias]] → [Alias](brain://note/Target)
        let linked = s.replacing(/\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]+))?\]\]/) { m in
            let target = String(m.1).trimmingCharacters(in: .whitespaces)
            let label = m.2.map(String.init) ?? target
            let enc = target.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? target
            return "[\(label)](brain://note/\(enc))"
        }
        let opts = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace)
        return (try? AttributedString(markdown: linked, options: opts)) ?? AttributedString(s)
    }
}
