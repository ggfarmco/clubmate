#if os(macOS)
import AppKit
import WebKit

public struct DocumentSpot {
    public let key: String
    public let before: String
    public let after: String
    public let selected: Bool
    public let rect: CGRect

    init?(_ reply: Any?, zoom: CGFloat) {
        guard let reply = reply as? [String: Any], let key = reply["key"] as? String, let box = reply["rect"] as? [Double], box.count == 4 else { return nil }
        self.key = key
        before = reply["before"] as? String ?? ""
        after = reply["after"] as? String ?? ""
        selected = reply["selected"] as? Bool == true
        rect = CGRect(x: box[0] * zoom, y: box[1] * zoom, width: box[2] * zoom, height: box[3] * zoom)
    }
}

@MainActor
public struct DocumentField {
    public let view: NSView
    public let document: String
    public let key: String
    private let page: DocumentController

    public init?(focused responder: NSResponder?) {
        guard let web = sequence(first: responder as? NSView, next: { $0?.superview }).lazy.compactMap({ $0 as? DocumentWKWebView }).first,
              let page = web.page, let key = page.field else { return nil }
        view = web
        document = page.path
        self.key = key
        self.page = page
    }

    public func spot() async -> DocumentSpot? {
        await page.spot().flatMap { $0.key == key ? $0 : nil }
    }

    public func insert(_ text: String) async -> Bool {
        await page.insert(text, into: key)
    }
}
#endif
