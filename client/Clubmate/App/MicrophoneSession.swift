import AVFoundation
import Foundation

import ClubmateKit

@MainActor
final class MicrophoneSession {
    static let stopLimit = Duration.seconds(2)

    private let rig: MicrophoneRig
    private let pipe: CapturePipe
    private let device: AVCaptureDevice?
    private let onTrouble: @MainActor (MicrophoneSession, String) -> Void
    private var observers: [NSObjectProtocol] = []
    private var stopping: Task<Void, Never>?
    let opened = SuspendingClock.now

    var lastAudio: SuspendingClock.Instant? { pipe.lastAudio }

    var connected: Bool { device?.isConnected ?? true }

    init(device: AVCaptureDevice?, chunk: Int, onChunk: @escaping @MainActor @Sendable (Data) -> Void, onTrouble: @escaping @MainActor (MicrophoneSession, String) -> Void) {
        self.device = device
        self.onTrouble = onTrouble
        let relay = MicrophoneRelay()
        pipe = CapturePipe(chunk: chunk, onChunk: onChunk) { event in relay.session?.heard(event) }
        rig = MicrophoneRig(device: device, pipe: pipe) { problem in
            DispatchQueue.main.async { MainActor.assumeIsolated { relay.session?.trouble(problem) } }
        }
        relay.session = self
    }

    func start() {
        let center = NotificationCenter.default
        observers = [
            center.addObserver(forName: AVCaptureSession.runtimeErrorNotification, object: rig.session, queue: .main) { [weak self] note in
                let problem = (note.userInfo?[AVCaptureSessionErrorKey] as? NSError).map { "runtime error \($0.domain) \($0.code)" } ?? "runtime error"
                MainActor.assumeIsolated { self?.trouble(problem) }
            },
            center.addObserver(forName: AVCaptureSession.didStopRunningNotification, object: rig.session, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.trouble("the session stopped") }
            },
        ]
        if let device {
            observers.append(center.addObserver(forName: AVCaptureDevice.wasDisconnectedNotification, object: device, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.trouble("the microphone was disconnected") }
            })
        }
        rig.start()
    }

    func stop() async {
        if stopping == nil {
            observers.forEach(NotificationCenter.default.removeObserver)
            observers = []
            stopping = Task { [rig, pipe] in
                if await !pipe.drain(within: Self.stopLimit, stop: rig.stop) {
                    captureLog.error("the microphone did not stop in \(Self.stopLimit)")
                }
            }
        }
        await stopping?.value
    }

    private func heard(_ event: CapturePipe.Event) {
        switch event {
        case .firstAudio:
            captureLog.notice("first sound after \((SuspendingClock.now - opened).formatted(.units(allowed: [.milliseconds], width: .narrow)))")
        case .refused(let format):
            trouble("the format can't be converted: \(format)")
        }
    }

    private func trouble(_ problem: String) {
        guard stopping == nil else { return }
        captureLog.error("capture: \(problem)")
        onTrouble(self, problem)
    }
}

@MainActor
private final class MicrophoneRelay {
    weak var session: MicrophoneSession?
}

private final class MicrophoneRig: NSObject, AVCaptureAudioDataOutputSampleBufferDelegate, @unchecked Sendable {
    let session = AVCaptureSession()
    private let device: AVCaptureDevice?
    private let pipe: CapturePipe
    private let onProblem: @Sendable (String) -> Void
    private let work = DispatchQueue(label: "app.clubmate.microphone.session")
    private let buffers = DispatchQueue(label: "app.clubmate.microphone.buffers")

    init(device: AVCaptureDevice?, pipe: CapturePipe, onProblem: @escaping @Sendable (String) -> Void) {
        self.device = device
        self.pipe = pipe
        self.onProblem = onProblem
    }

    func start() {
        work.async { [self] in
            if let problem = open() { onProblem(problem) }
        }
    }

    func stop(_ done: @escaping @Sendable () -> Void) {
        work.async { [self] in
            if session.isRunning {
                captureLog.step("stop the session")
                session.stopRunning()
            }
            done()
        }
    }

    private func open() -> String? {
        guard let device else {
            captureLog.step("start the session (test failure)")
            return "the start failed on purpose"
        }
        captureLog.step("open the device")
        let input: AVCaptureDeviceInput
        do {
            input = try AVCaptureDeviceInput(device: device)
        } catch {
            let error = error as NSError
            return "the device can't be opened: \(error.domain) \(error.code)"
        }
        captureLog.step("add the input and the output")
        let output = AVCaptureAudioDataOutput()
        output.setSampleBufferDelegate(self, queue: buffers)
        session.beginConfiguration()
        let fits = session.canAddInput(input)
        if fits { session.addInput(input) }
        let taps = session.canAddOutput(output)
        if taps { session.addOutput(output) }
        session.commitConfiguration()
        guard fits else { return "the session refused the input" }
        guard taps else { return "the session refused the output" }
        captureLog.step("start the session")
        session.startRunning()
        return session.isRunning ? nil : "the session did not start"
    }

    func captureOutput(_ output: AVCaptureOutput, didOutput sampleBuffer: CMSampleBuffer, from connection: AVCaptureConnection) {
        pipe.take(sampleBuffer)
    }
}
