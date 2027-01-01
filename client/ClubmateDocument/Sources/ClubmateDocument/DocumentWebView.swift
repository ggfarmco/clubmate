import SwiftUI
import WebKit

/// An entry of the app at the top of the menu of the page. `run` gets the selected text, or nil.
public struct DocumentMenuItem {
    let title: String
    let icon: String
    let run: @MainActor (String?) -> Void

    public init(title: String, icon: String, run: @escaping @MainActor (String?) -> Void) {
        self.title = title
        self.icon = icon
        self.run = run
    }
}

public struct DocumentWebView: View {
    private let content: DocumentContent
    private let theme: DocumentTheme
    private let size: DocumentSize
    private let zoom: DocumentZoom?
    private let find: DocumentFind?
    private let header: AnyView?
    private let onScroll: ((Double) -> Void)?
    private let warm: Bool
    private let place: Double?
    private let onPlace: ((Double) -> Void)?
    private let onLink: (DocumentLink) -> Void
    private let onAsk: ((String) -> Void)?
    private let ask: DocumentAsk?
    private let review: DocumentReview?
    private let typed: [String]
    private let onEnlarge: ((DocumentFigure) -> Void)?
    private let menuItem: DocumentMenuItem?
    @State private var height: CGFloat = 0

    public init(content: DocumentContent, theme: DocumentTheme, size: DocumentSize, zoom: DocumentZoom? = nil, find: DocumentFind? = nil, header: AnyView? = nil, onScroll: ((Double) -> Void)? = nil, warm: Bool = false, place: Double? = nil, onPlace: ((Double) -> Void)? = nil, onAsk: ((String) -> Void)? = nil, ask: DocumentAsk? = nil, review: DocumentReview? = nil, typed: [String] = [], onEnlarge: ((DocumentFigure) -> Void)? = nil, menuItem: DocumentMenuItem? = nil, onLink: @escaping (DocumentLink) -> Void) {
        self.content = content
        self.theme = theme
        self.size = size
        self.zoom = zoom
        self.find = find
        self.header = header
        self.onScroll = onScroll
        self.warm = warm
        self.place = place
        self.onPlace = onPlace
        self.onLink = onLink
        self.onAsk = onAsk
        self.ask = ask
        self.review = review
        self.typed = typed
        self.onEnlarge = onEnlarge
        self.menuItem = menuItem
    }

    public static func prepare() {
        DocumentController.prepare()
    }

    public var body: some View {
        let size: DocumentSize = content.kind == .artifact ? .fill : size
        var theme = theme
        theme.nativeZoom = onEnlarge != nil
        return DocumentRepresentable(content: content, theme: theme, size: size, zoom: zoom, find: find, scale: zoom?.scale ?? 1, header: header, onScroll: onScroll, warm: warm, place: place, onPlace: onPlace, onAsk: onAsk, ask: ask, review: review, typed: typed, onEnlarge: onEnlarge, menuItem: menuItem, onLink: onLink) { height = $0 }
            .id(content.kind)
            .frame(height: size == .fit ? height : nil)
    }
}

@MainActor
private struct DocumentRepresentable {
    let content: DocumentContent
    let theme: DocumentTheme
    let size: DocumentSize
    let zoom: DocumentZoom?
    let find: DocumentFind?
    let scale: Double
    let header: AnyView?
    let onScroll: ((Double) -> Void)?
    let warm: Bool
    let place: Double?
    let onPlace: ((Double) -> Void)?
    let onAsk: ((String) -> Void)?
    let ask: DocumentAsk?
    let review: DocumentReview?
    let typed: [String]
    let onEnlarge: ((DocumentFigure) -> Void)?
    let menuItem: DocumentMenuItem?
    let onLink: (DocumentLink) -> Void
    let onHeight: (CGFloat) -> Void

    func makeCoordinator() -> DocumentController {
        warm ? DocumentController.make(kind: content.kind) : DocumentController(kind: content.kind)
    }

    private func update(_ controller: DocumentController) {
        controller.onLink = onLink
        controller.onHeight = onHeight
        controller.onScroll = onScroll
        controller.onPlace = onPlace
        controller.onAsk = onAsk
        controller.typed = typed
        controller.onEnlarge = onEnlarge
        controller.menuItem = menuItem
        if ask?.controller !== controller { ask?.controller = controller }
        if review?.controller !== controller { review?.controller = controller }
        if controller.review !== review { controller.review = review }
        controller.restore(place)
        #if os(iOS)
        controller.setHeader(header)
        #endif
        if controller.zoom !== zoom { controller.zoom = zoom }
        if controller.finder !== find { controller.finder = find }
        controller.show(content, theme: theme, size: size)
        controller.setScale(scale)
    }
}

#if os(macOS)
extension DocumentRepresentable: NSViewRepresentable {
    func makeNSView(context: Context) -> WKWebView {
        context.coordinator.webView
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        update(context.coordinator)
    }

    static func dismantleNSView(_ view: WKWebView, coordinator: DocumentController) {
        coordinator.close()
    }
}
#else
extension DocumentRepresentable: UIViewRepresentable {
    func makeUIView(context: Context) -> WKWebView {
        context.coordinator.webView
    }

    func updateUIView(_ view: WKWebView, context: Context) {
        update(context.coordinator)
    }

    static func dismantleUIView(_ view: WKWebView, coordinator: DocumentController) {
        coordinator.close()
    }
}
#endif
