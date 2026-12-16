import Foundation
import Observation

/// Speech to text for the message box. On-device only: audio never leaves the phone.
/// The text lands in the draft for the user to read and send; it is never sent automatically.
#if os(iOS)
import AVFoundation
import Speech

@MainActor @Observable
final class Dictation {
    private(set) var listening = false
    private(set) var error: String?
    let available = true

    @ObservationIgnored private let recognizer = SFSpeechRecognizer(locale: .current)
    @ObservationIgnored private let engine = AVAudioEngine()
    @ObservationIgnored private var request: SFSpeechAudioBufferRecognitionRequest?
    @ObservationIgnored private var task: SFSpeechRecognitionTask?

    func toggle(base: String, onText: @escaping @MainActor (String) -> Void) {
        if listening { stop(); return }
        error = nil
        Task { await start(base: base, onText: onText) }
    }

    func stop() {
        guard listening else { return }
        engine.stop(); engine.inputNode.removeTap(onBus: 0)
        request?.endAudio(); task?.cancel()
        request = nil; task = nil; listening = false
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    private func start(base: String, onText: @escaping @MainActor (String) -> Void) async {
        guard let recognizer, recognizer.isAvailable, recognizer.supportsOnDeviceRecognition else {
            error = "On-device dictation isn't available for this language. Add it in Settings → General → Keyboard → Dictation."
            return
        }
        guard await Self.authorized() else {
            error = "Allow Microphone and Speech Recognition for herdr in Settings to dictate."
            return
        }
        let req = SFSpeechAudioBufferRecognitionRequest()
        req.requiresOnDeviceRecognition = true
        req.shouldReportPartialResults = true
        do {
            let s = AVAudioSession.sharedInstance()
            try s.setCategory(.record, mode: .measurement, options: .duckOthers)
            try s.setActive(true, options: .notifyOthersOnDeactivation)
            Self.tap(engine.inputNode, req)
            engine.prepare(); try engine.start()
        } catch {
            self.error = "Couldn't start the microphone."
            return
        }
        request = req
        let prefix = base.trimmingCharacters(in: .whitespacesAndNewlines)
        task = Self.recognize(recognizer, req) { [weak self] text, failed in
            Task { @MainActor in
                guard let self, self.request === req else { return }
                if let text { onText(prefix.isEmpty ? text : prefix + " " + text) }
                if failed { self.stop() }
            }
        }
        listening = true
    }

    // Audio and recognition callbacks run off the main actor, so build them outside it.
    private nonisolated static func tap(_ input: AVAudioInputNode, _ req: SFSpeechAudioBufferRecognitionRequest) {
        input.installTap(onBus: 0, bufferSize: 1024, format: input.outputFormat(forBus: 0)) { buf, _ in req.append(buf) }
    }

    private nonisolated static func recognize(_ r: SFSpeechRecognizer, _ req: SFSpeechAudioBufferRecognitionRequest,
                                              deliver: @escaping @Sendable (String?, Bool) -> Void) -> SFSpeechRecognitionTask {
        r.recognitionTask(with: req) { result, error in
            deliver(result?.bestTranscription.formattedString, error != nil || result?.isFinal == true)
        }
    }

    private nonisolated static func authorized() async -> Bool {
        let speech = await withCheckedContinuation { c in SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0 == .authorized) } }
        guard speech else { return false }
        return await AVAudioApplication.requestRecordPermission()
    }
}
#else
@MainActor @Observable
final class Dictation {
    let listening = false
    let error: String? = nil
    let available = false
    func toggle(base: String, onText: @escaping @MainActor (String) -> Void) {}
    func stop() {}
}
#endif
