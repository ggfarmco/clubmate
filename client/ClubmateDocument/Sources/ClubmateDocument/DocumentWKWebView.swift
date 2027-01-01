import WebKit

final class DocumentWKWebView: WKWebView {
    var passesVerticalScroll = false
    private var passing = false
    var item: (title: String, icon: String, run: () -> Void)?

    #if os(macOS)
    weak var page: DocumentController?

    override func scrollWheel(with event: NSEvent) {
        guard passesVerticalScroll, !event.modifierFlags.contains(.command) else { return super.scrollWheel(with: event) }
        if event.scrollingDeltaX != 0 || event.scrollingDeltaY != 0 {
            passing = abs(event.scrollingDeltaY) >= abs(event.scrollingDeltaX)
        }
        guard passing, let next = nextResponder else { return super.scrollWheel(with: event) }
        next.scrollWheel(with: event)
    }

    /// WebKit gives ⌘V to the page before the menu sees it.
    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if event.keyCode == 9, event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command, takesPaste() { return true }
        return super.performKeyEquivalent(with: event)
    }

    private func takesPaste() -> Bool {
        guard window?.firstResponder === self, let review = page?.review, let field = review.field else { return false }
        return review.onBoard(.general, field)
    }

    /// Paste of the menu. WebKit has this method and does not declare it, so Swift cannot call super.
    @objc func paste(_ sender: Any?) {
        guard !takesPaste(), let method = class_getMethodImplementation(WKWebView.self, #selector(paste(_:))) else { return }
        unsafeBitCast(method, to: (@convention(c) (AnyObject, Selector, Any?) -> Void).self)(self, #selector(paste(_:)), sender)
    }

    /// The page says where the files are while they move. An empty key is that place.
    override func performDragOperation(_ sender: any NSDraggingInfo) -> Bool {
        guard page?.review?.onBoard(sender.draggingPasteboard, "") == true else { return super.performDragOperation(sender) }
        super.draggingExited(sender)
        return true
    }
    #endif

    #if os(macOS)
    override func willOpenMenu(_ menu: NSMenu, with event: NSEvent) {
        super.willOpenMenu(menu, with: event)
        guard let item else { return }
        let entry = NSMenuItem(title: item.title, action: #selector(runItem), keyEquivalent: "")
        entry.target = self
        menu.insertItem(entry, at: 0)
        menu.insertItem(.separator(), at: 1)
    }

    @objc private func runItem() {
        item?.run()
    }
    #endif

    #if os(iOS)
    override func buildMenu(with builder: any UIMenuBuilder) {
        super.buildMenu(with: builder)
        // With no selection the entry would keep alone a menu that the page has closed.
        guard let item, builder.system == .context, canPerformAction(#selector(copy(_:)), withSender: nil) else { return }
        let entry = UIAction(title: item.title, image: UIImage(systemName: item.icon)) { _ in item.run() }
        builder.insertSibling(UIMenu(options: .displayInline, children: [entry]), beforeMenu: .standardEdit)
    }

    var header: UIView? {
        didSet {
            guard header !== oldValue else { return }
            oldValue?.removeFromSuperview()
            if let header { scrollView.addSubview(header) }
            setNeedsLayout()
        }
    }
    private var headerHeight: CGFloat = 0
    var textHeight: CGFloat? {
        didSet { if textHeight != oldValue { fitShortPage() } }
    }
    private var sizeWatch: NSKeyValueObservation?

    /// WebKit makes a page at least as high as the screen and does not count the header. A page that fits with its header must not scroll by that height.
    private func fitShortPage() {
        guard let textHeight else { return }
        let bottom = -max(0, min(headerHeight, scrollView.contentSize.height - textHeight * scrollView.zoomScale))
        if abs(scrollView.contentInset.bottom - bottom) > 0.5 { scrollView.contentInset.bottom = bottom }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        let height = header.map { ceil($0.sizeThatFits(CGSize(width: bounds.width, height: .greatestFiniteMagnitude)).height) } ?? 0
        header?.frame = CGRect(x: 0, y: -height, width: bounds.width, height: height)
        if header != nil, sizeWatch == nil {
            sizeWatch = scrollView.observe(\.contentSize) { [weak self] _, _ in MainActor.assumeIsolated { self?.fitShortPage() } }
        }
        guard height != headerHeight else { return }
        let atTop = scrollView.contentOffset.y <= -scrollView.adjustedContentInset.top + 1
        scrollView.contentInset.top += height - headerHeight
        headerHeight = height
        fitShortPage()
        if atTop { scrollView.contentOffset.y = -scrollView.adjustedContentInset.top }
    }

    private weak var scrolledScreen: UIViewController?

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window == nil, scrolledScreen?.contentScrollView(for: .top) === scrollView { scrolledScreen?.setContentScrollView(nil) }
        guard window != nil, scrollView.isScrollEnabled else { return }
        var responder = next
        while let current = responder, !(current is UIViewController) { responder = current.next }
        scrolledScreen = responder as? UIViewController
        scrolledScreen?.setContentScrollView(scrollView)
    }
    #endif
}
