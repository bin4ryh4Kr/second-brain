import AVFoundation
import Speech

/// Push-to-talk dictation using Apple's speech recognizer, forced on-device
/// so audio never leaves the Mac.
@MainActor
@Observable
final class SpeechInput {
    var transcript = ""
    var isListening = false
    var error: String?

    private let recognizer = SFSpeechRecognizer(locale: Locale.current) ?? SFSpeechRecognizer(locale: Locale(identifier: "en-US"))
    private let engine = AVAudioEngine()
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var task: SFSpeechRecognitionTask?

    func toggle() async {
        if isListening { stop() } else { await start() }
    }

    func start() async {
        error = nil
        transcript = ""
        let speechOK = await withCheckedContinuation { c in
            SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0 == .authorized) }
        }
        guard speechOK else {
            error = "Speech recognition is off. Enable it in System Settings › Privacy & Security › Speech Recognition."
            return
        }
        let micOK = await AVCaptureDevice.requestAccess(for: .audio)
        guard micOK else {
            error = "Microphone access is off. Enable it in System Settings › Privacy & Security › Microphone."
            return
        }
        guard let recognizer, recognizer.isAvailable else {
            error = "Speech recognizer unavailable for this language."
            return
        }

        let req = SFSpeechAudioBufferRecognitionRequest()
        req.shouldReportPartialResults = true
        if recognizer.supportsOnDeviceRecognition { req.requiresOnDeviceRecognition = true }
        request = req

        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        input.removeTap(onBus: 0)
        input.installTap(onBus: 0, bufferSize: 1024, format: format) { buffer, _ in req.append(buffer) }
        engine.prepare()
        do { try engine.start() } catch {
            self.error = "Couldn't start the microphone: \(error.localizedDescription)"
            return
        }
        isListening = true
        task = recognizer.recognitionTask(with: req) { [weak self] result, err in
            Task { @MainActor in
                guard let self else { return }
                if let result { self.transcript = result.bestTranscription.formattedString }
                if err != nil || result?.isFinal == true { self.stop() }
            }
        }
    }

    func stop() {
        guard isListening else { return }
        engine.stop()
        engine.inputNode.removeTap(onBus: 0)
        request?.endAudio()
        task?.finish()
        request = nil
        task = nil
        isListening = false
    }
}

/// Reads answers aloud with the system voice.
@MainActor
final class Speaker {
    static let shared = Speaker()
    private let synth = AVSpeechSynthesizer()

    func speak(_ markdown: String) {
        stop()
        // Strip Markdown so the voice doesn't read symbols.
        var text = markdown.replacing(/\[\[([^\]|]+)(\|[^\]]+)?\]\]/) { String($0.1) }
        text = text.replacing(/[#*_`>]+/, with: "")
        text = text.replacing(/\[([^\]]+)\]\([^)]+\)/) { String($0.1) }
        let u = AVSpeechUtterance(string: text)
        u.rate = AVSpeechUtteranceDefaultSpeechRate * 1.05
        synth.speak(u)
    }

    func stop() { if synth.isSpeaking { synth.stopSpeaking(at: .immediate) } }
}
