import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers
import WebKit

public struct BoardImage: Sendable {
    public let png: Data
    public let width: Int
    public let height: Int
    public let broken: Int
}

public struct BoardError: Error, Sendable, CustomStringConvertible {
    public let description: String

    init(_ description: String) {
        self.description = description
    }
}

@MainActor
public final class BoardRenderer {
    public static let shared = BoardRenderer()

    public static let maxPixelWidth: CGFloat = 2520
    public static let maxHeight = 8000
    static let loadTimeout: Duration = .seconds(20)
    static let measureTimeout: Duration = .seconds(15)
    static let releaseAfter: Duration = .seconds(20)
    static let noRTC = """
    for (const k of ["RTCPeerConnection", "webkitRTCPeerConnection", "RTCDataChannel", "RTCRtpSender", "RTCRtpReceiver", "RTCIceCandidate"]) {
      try { Object.defineProperty(window, k, { value: undefined, writable: false, configurable: false }) } catch (e) {}
    }
    """
    static let settleScript = """
    const ready = () => Promise.all([document.fonts ? document.fonts.ready : null, ...Array.from(document.images).map(i => i.complete ? null : new Promise(r => { i.onload = r; i.onerror = r }))]);
    const wait = ms => new Promise(r => setTimeout(r, ms));
    await Promise.race([(async () => { await ready(); await wait(200); await ready(); await wait(50) })(), wait(12000)]);
    const h = document.documentElement, b = document.body;
    const scroll = Math.max(h.scrollHeight, b ? b.scrollHeight : 0);
    const broken = Array.from(document.images).filter(i => i.complete && i.naturalWidth === 0).length;
    return [Math.ceil(scroll > window.innerHeight ? scroll : Math.max(h.getBoundingClientRect().height, b ? b.scrollHeight : 0)), broken]
    """
    private static let blockRules = #"[{"trigger":{"url-filter":"^https?://"},"action":{"type":"block"}},{"trigger":{"url-filter":"^wss?://"},"action":{"type":"block"}},{"trigger":{"url-filter":"^ftp://"},"action":{"type":"block"}}]"#

    private let drawLimit: Duration
    private let totalLimit: Duration
    private var queue: Task<Void, Never>?
    private var rules: WKContentRuleList?

    public init(drawLimit: Duration = .seconds(45), totalLimit: Duration = .seconds(75)) {
        self.drawLimit = drawLimit
        self.totalLimit = totalLimit
    }

    public func render(file: URL, root: URL, width: Int, height: Int?, maxBytes: Int) async throws -> BoardImage {
        guard Self.inside(file, root) else { throw BoardError("the board is not inside its folder") }
        let arrived = ContinuousClock.now
        let previous = queue
        let (drawLimit, totalLimit) = (self.drawLimit, self.totalLimit)
        let task = Task { () -> (result: Result<BoardImage, Error>, drawing: Task<BoardImage, Error>?) in
            await previous?.value
            let left = totalLimit - (ContinuousClock.now - arrived)
            guard left > .zero else { return (.failure(BoardError("this board waited \(totalLimit.seconds) s behind other boards and was not drawn")), nil) }
            let limit = min(drawLimit, left)
            let drawing = Task { @MainActor [self] in
                try await draw(file: file, root: root, width: width, height: height, maxBytes: maxBytes)
            }
            do {
                let image = try await Self.within(limit, "the page took longer than \(limit.seconds) s to draw") {
                    try await withTaskCancellationHandler { try await drawing.value } onCancel: { drawing.cancel() }
                }
                return (.success(image), drawing)
            } catch let error as BoardError {
                return (.failure(error), drawing)
            } catch {
                return (.failure(BoardError("the page could not be drawn: \(error.localizedDescription)")), drawing)
            }
        }
        queue = Task { await Self.settled(task.value.drawing, Self.releaseAfter) }
        return try await Self.within(totalLimit, "this board waited more than \(totalLimit.seconds) s behind other boards") { try await task.value.result.get() }
    }

    static func inside(_ file: URL, _ root: URL) -> Bool {
        let file = file.resolvingSymlinksInPath().standardizedFileURL.pathComponents
        let root = root.resolvingSymlinksInPath().standardizedFileURL.pathComponents
        return file.count > root.count && Array(file.prefix(root.count)) == root
    }

    private static func settled(_ drawing: Task<BoardImage, Error>?, _ grace: Duration) async {
        guard let drawing else { return }
        await withTaskGroup(of: Void.self) { group in
            group.addTask { _ = await drawing.result }
            group.addTask { try? await Task.sleep(for: grace) }
            await group.next()
            group.cancelAll()
        }
    }

    private static func within<T: Sendable>(_ limit: Duration, _ message: String, _ work: @escaping @MainActor () async throws -> T) async throws -> T {
        try await withCheckedThrowingContinuation { continuation in
            let race = BoardRace(continuation)
            let job = Task { @MainActor in
                do { race.finish(.success(try await work())) } catch { race.finish(.failure(error)) }
            }
            race.timer = Task { @MainActor in
                try? await Task.sleep(for: limit)
                job.cancel()
                race.finish(.failure(BoardError(message)))
            }
        }
    }

    private func draw(file: URL, root: URL, width: Int, height: Int?, maxBytes: Int) async throws -> BoardImage {
        let webView = try await makeWebView(width: width)
        defer {
            webView.stopLoading()
            webView.navigationDelegate = nil
        }
        let real = file.resolvingSymlinksInPath().standardizedFileURL
        guard Self.inside(real, root) else { throw BoardError("the board is not inside its folder") }
        try await BoardLoad.run(webView, file: real, root: real.deletingLastPathComponent())
        try Task.checkCancellation()
        var (content, broken) = try await Self.measure(webView)
        if let height { content = min(content, height) }
        guard content > 0 else { throw BoardError("the page is empty") }
        guard content <= Self.maxHeight else {
            throw BoardError("the page is \(content) px tall; the limit is \(Self.maxHeight): set height to take its top part")
        }
        webView.frame.size.height = CGFloat(content)
        if height == nil {
            let (again, missing) = try await Self.measure(webView)
            broken = missing
            if again != content, again <= Self.maxHeight {
                content = again
                webView.frame.size.height = CGFloat(content)
            }
        }
        try Task.checkCancellation()
        let rect = CGRect(x: 0, y: 0, width: CGFloat(width), height: CGFloat(content))
        var scale = min(2, Self.maxPixelWidth / rect.width)
        for _ in 0..<4 {
            guard let image = await WebSnapshot.image(webView, rect, scale: scale, atLeast: 0.1) else {
                throw BoardError("the page could not be captured")
            }
            if let png = Self.png(image), png.count <= maxBytes {
                return BoardImage(png: png, width: image.width, height: image.height, broken: broken)
            }
            scale *= 0.65
        }
        throw BoardError("the picture is over \(maxBytes / 1024) KiB even when scaled down: make the board smaller or set height")
    }

    private func makeWebView(width: Int) async throws -> WKWebView {
        let configuration = WKWebViewConfiguration()
        #if os(macOS)
        for name in ["_setPeerConnectionEnabled:", "_setDNSPrefetchingEnabled:", "_setMediaDevicesEnabled:"] {
            Self.turnOff(configuration.preferences, Selector((name)))
        }
        #endif
        configuration.websiteDataStore = .nonPersistent()
        if rules == nil {
            rules = try? await WKContentRuleListStore.default().compileContentRuleList(forIdentifier: "clubmate.board", encodedContentRuleList: Self.blockRules)
        }
        guard let rules else { throw BoardError("the network block could not be set up") }
        configuration.userContentController.add(rules)
        configuration.userContentController.addUserScript(WKUserScript(source: Self.noRTC, injectionTime: .atDocumentStart, forMainFrameOnly: false))
        let webView = WKWebView(frame: CGRect(x: 0, y: 0, width: width, height: 900), configuration: configuration)
        #if os(macOS)
        webView.appearance = NSAppearance(named: .aqua)
        #endif
        return webView
    }

    #if os(macOS)
    private static func turnOff(_ preferences: WKPreferences, _ setter: Selector) {
        guard let method = class_getInstanceMethod(type(of: preferences), setter) else { return }
        typealias SetBool = @convention(c) (AnyObject, Selector, Bool) -> Void
        unsafeBitCast(method_getImplementation(method), to: SetBool.self)(preferences, setter, false)
    }
    #endif

    private static func measure(_ webView: WKWebView) async throws -> (height: Int, broken: Int) {
        let answer = try await within(measureTimeout, "the page did not answer in \(measureTimeout.seconds) s") {
            try await webView.callAsyncJavaScript(settleScript, contentWorld: .page) as? [NSNumber]
        }
        guard let values = answer, values.count == 2 else {
            throw BoardError("the page did not answer")
        }
        return (values[0].intValue, values[1].intValue)
    }

    static func png(_ image: CGImage) -> Data? {
        let data = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(destination, image, nil)
        return CGImageDestinationFinalize(destination) ? data as Data : nil
    }
}

private extension Duration {
    var seconds: Int { Int(components.seconds) }
}

@MainActor
private final class BoardRace<T: Sendable> {
    private var continuation: CheckedContinuation<T, Error>?
    var timer: Task<Void, Never>?

    init(_ continuation: CheckedContinuation<T, Error>) {
        self.continuation = continuation
    }

    func finish(_ result: Result<T, Error>) {
        guard let continuation else { return }
        self.continuation = nil
        timer?.cancel()
        continuation.resume(with: result)
    }
}

@MainActor
private final class BoardLoad: NSObject, WKNavigationDelegate {
    private var continuation: CheckedContinuation<Void, Error>?
    private var cancelled = false

    static func run(_ webView: WKWebView, file: URL, root: URL) async throws {
        let load = BoardLoad()
        webView.navigationDelegate = load
        let timeout = Task {
            try await Task.sleep(for: BoardRenderer.loadTimeout)
            load.finish(BoardError("the page did not finish loading in 20 seconds"))
        }
        defer { timeout.cancel() }
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                load.continuation = continuation
                if load.cancelled || Task.isCancelled {
                    load.finish(CancellationError())
                    return
                }
                webView.loadFileURL(file, allowingReadAccessTo: root)
            }
        } onCancel: {
            Task { @MainActor in
                load.cancelled = true
                webView.stopLoading()
                load.finish(CancellationError())
            }
        }
    }

    private func finish(_ error: Error?) {
        guard let continuation else { return }
        self.continuation = nil
        if let error { continuation.resume(throwing: error) } else { continuation.resume() }
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        finish(nil)
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        finish(BoardError("the page did not load: \(error.localizedDescription)"))
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        finish(BoardError("the page did not load: \(error.localizedDescription)"))
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        finish(BoardError("the page crashed"))
    }
}
