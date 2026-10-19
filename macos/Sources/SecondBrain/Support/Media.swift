import AppKit
import AVFoundation
import SwiftUI
import UniformTypeIdentifiers

/// Photos and recordings: picking, shrinking, recording, and showing the ones
/// stored in the vault.
enum Media {
    /// Re-encodes an image as JPEG no larger than `maxSide` pixels. Vision
    /// models downscale anyway; sending less keeps a CPU-only server fast.
    static func jpeg(_ image: NSImage, maxSide: CGFloat = 1280, quality: CGFloat = 0.82) -> Data? {
        guard let cg = image.cgImage(forProposedRect: nil, context: nil, hints: nil) else { return nil }
        let w = CGFloat(cg.width), h = CGFloat(cg.height)
        let scale = min(1, maxSide / max(w, h))
        let size = NSSize(width: (w * scale).rounded(), height: (h * scale).rounded())
        guard let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(size.width), pixelsHigh: Int(size.height),
                                         bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                         colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else { return nil }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
        NSColor.white.setFill() // transparent PNGs would turn black in JPEG
        NSRect(origin: .zero, size: size).fill()
        NSImage(cgImage: cg, size: size).draw(in: NSRect(origin: .zero, size: size))
        NSGraphicsContext.restoreGraphicsState()
        return rep.representation(using: .jpeg, properties: [.compressionFactor: quality])
    }

    static func imageAttachment(_ url: URL) -> Attachment? {
        guard let img = NSImage(contentsOf: url), let data = jpeg(img) else { return nil }
        return Attachment(name: url.deletingPathExtension().lastPathComponent + ".jpg", type: "image/jpeg", data: data)
    }

    static func audioAttachment(_ url: URL) -> Attachment? {
        guard let data = try? Data(contentsOf: url) else { return nil }
        let type = UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "audio/mp4"
        return Attachment(name: url.lastPathComponent, type: type, data: data)
    }

    /// Any supported file: images are shrunk, recordings are sent as they are.
    static func attachment(_ url: URL) -> Attachment? {
        let type = UTType(filenameExtension: url.pathExtension)
        if type?.conforms(to: .image) == true { return imageAttachment(url) }
        if type?.conforms(to: .audio) == true { return audioAttachment(url) }
        return nil
    }

    @MainActor
    static func pick(_ types: [UTType]) -> [URL] {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = types
        panel.allowsMultipleSelection = true
        panel.canChooseDirectories = false
        return panel.runModal() == .OK ? panel.urls : []
    }
}

/// Records a voice memo to an AAC .m4a file, the format phones use too.
@MainActor
@Observable
final class MemoRecorder {
    var isRecording = false
    var elapsed: TimeInterval = 0
    var error: String?
    private var recorder: AVAudioRecorder?
    private var timer: Timer?

    func start() async {
        error = nil
        guard await AVCaptureDevice.requestAccess(for: .audio) else {
            error = "Microphone access is off. Enable it in System Settings › Privacy & Security › Microphone."
            return
        }
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("memo-\(UUID().uuidString).m4a")
        let settings: [String: Any] = [AVFormatIDKey: kAudioFormatMPEG4AAC, AVSampleRateKey: 44_100,
                                       AVNumberOfChannelsKey: 1, AVEncoderAudioQualityKey: AVAudioQuality.high.rawValue]
        do {
            let r = try AVAudioRecorder(url: url, settings: settings)
            guard r.record() else { error = "Couldn't start recording"; return }
            recorder = r
            isRecording = true
            elapsed = 0
            timer = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { [weak self] _ in
                Task { @MainActor in self?.elapsed = self?.recorder?.currentTime ?? 0 }
            }
        } catch {
            self.error = "Couldn't start recording: \(error.localizedDescription)"
        }
    }

    /// Stops and returns the recording, or nil if nothing was recorded.
    func stop() -> Attachment? {
        timer?.invalidate()
        timer = nil
        guard let r = recorder else { return nil }
        r.stop()
        recorder = nil
        isRecording = false
        defer { try? FileManager.default.removeItem(at: r.url) }
        guard let data = try? Data(contentsOf: r.url), data.count > 1000 else { return nil }
        let f = DateFormatter()
        f.dateFormat = "yyyy-MM-dd HHmm"
        return Attachment(name: "Voice memo \(f.string(from: Date())).m4a", type: "audio/mp4", data: data)
    }

    var clock: String { String(format: "%d:%02d", Int(elapsed) / 60, Int(elapsed) % 60) }
}

/// A pending attachment in a composer, with a remove button.
struct AttachmentChip: View {
    var attachment: Attachment
    var onRemove: () -> Void

    var body: some View {
        HStack(spacing: 6) {
            if attachment.isImage, let img = NSImage(data: attachment.data) {
                Image(nsImage: img).resizable().scaledToFill().frame(width: 34, height: 34).clipped()
            } else {
                Image(systemName: "waveform").foregroundStyle(Neon.lime).frame(width: 34, height: 34)
            }
            Text(attachment.name).font(Neon.mono(10)).foregroundStyle(Neon.text).lineLimit(1).frame(maxWidth: 140)
            Button(action: onRemove) { Image(systemName: "xmark").font(.system(size: 9, weight: .bold)) }
                .buttonStyle(.plain).foregroundStyle(Neon.dim).help("Remove")
        }
        .padding(4).padding(.trailing, 4)
        .background(Chamfer(cut: 5).fill(Neon.void))
        .overlay(Chamfer(cut: 5).strokeBorder(Neon.line))
    }
}

/// Shows an attachment stored in the vault: images inline, recordings as a
/// play button. Files are fetched through the API so the token is sent.
struct VaultAttachment: View {
    @Environment(AppState.self) private var state
    var path: String
    @State private var data: Data?
    @State private var failed = false
    @State private var player: AVAudioPlayer?
    @State private var playing = false

    private var isImage: Bool { UTType(filenameExtension: (path as NSString).pathExtension)?.conforms(to: .image) ?? false }

    var body: some View {
        Group {
            if isImage {
                if let data, let img = NSImage(data: data) {
                    Image(nsImage: img).resizable().scaledToFit().frame(maxWidth: 520, maxHeight: 420, alignment: .leading)
                        .overlay(Chamfer(cut: 6).strokeBorder(Neon.line))
                        .onTapGesture(count: 2) { open(data) }
                        .help("Double-click to open")
                } else {
                    placeholder("photo")
                }
            } else {
                Button { toggle() } label: {
                    Label((path as NSString).lastPathComponent, systemImage: playing ? "stop.fill" : "play.fill")
                        .font(Neon.mono(11)).foregroundStyle(Neon.lime)
                }
                .buttonStyle(.neon(Neon.lime, filled: false))
                .disabled(failed)
            }
        }
        .task(id: path) {
            do { data = try await state.api.file(path) } catch { failed = true }
        }
    }

    private func placeholder(_ icon: String) -> some View {
        Label(failed ? "Missing: \(path)" : "Loading…", systemImage: icon)
            .font(Neon.mono(11)).foregroundStyle(Neon.dim)
    }

    private func toggle() {
        if playing { player?.stop(); playing = false; return }
        guard let data, let p = try? AVAudioPlayer(data: data) else { failed = true; return }
        player = p
        p.play()
        playing = true
        Task {
            try? await Task.sleep(for: .seconds(p.duration))
            if player === p { playing = false }
        }
    }

    private func open(_ data: Data) {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent((path as NSString).lastPathComponent)
        try? data.write(to: url)
        NSWorkspace.shared.open(url)
    }
}
