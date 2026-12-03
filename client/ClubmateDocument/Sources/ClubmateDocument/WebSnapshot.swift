import CoreGraphics
import WebKit

@MainActor
enum WebSnapshot {
    static let maxSide: CGFloat = 16384
    static let maxPixels: CGFloat = 24_000_000
    private static var pixelRatios: [CGFloat: CGFloat] = [:]

    static func image(_ webView: WKWebView, _ rect: CGRect, scale wanted: CGFloat, atLeast floor: CGFloat = 1) async -> CGImage? {
        let scale = min(wanted, maxSide / rect.width, maxSide / rect.height, (maxPixels / (rect.width * rect.height)).squareRoot())
        guard scale >= floor else { return nil }
        let display = displayScale(webView)
        if let ratio = pixelRatios[display] {
            return await snapshot(webView, rect, width: rect.width * scale / ratio)
        }
        guard let probe = await snapshot(webView, rect, width: rect.width) else { return nil }
        let ratio = CGFloat(probe.width) / rect.width
        pixelRatios[display] = ratio
        return abs(ratio - scale) < 0.01 ? probe : await snapshot(webView, rect, width: rect.width * scale / ratio)
    }

    private static func displayScale(_ webView: WKWebView) -> CGFloat {
        #if os(macOS)
        webView.window?.backingScaleFactor ?? 0
        #else
        webView.traitCollection.displayScale
        #endif
    }

    private static func snapshot(_ webView: WKWebView, _ rect: CGRect, width: CGFloat) async -> CGImage? {
        let configuration = WKSnapshotConfiguration()
        configuration.rect = rect
        configuration.snapshotWidth = NSNumber(value: Double(width))
        configuration.afterScreenUpdates = true
        guard let image = try? await webView.takeSnapshot(configuration: configuration) else { return nil }
        #if os(macOS)
        return image.cgImage(forProposedRect: nil, context: nil, hints: nil)
        #else
        return image.cgImage
        #endif
    }
}
