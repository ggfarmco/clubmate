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
        guard let item, builder.system == .context else { return }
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

    override func layoutSubviews() {
        super.layoutSubviews()
        let height = header.map { ceil($0.sizeThatFits(CGSize(width: bounds.width, height: .greatestFiniteMagnitude)).height) } ?? 0
        header?.frame = CGRect(x: 0, y: -height, width: bounds.width, height: height)
        guard height != headerHeight else { return }
        let atTop = scrollView.contentOffset.y <= -scrollView.adjustedContentInset.top + 1
        scrollView.contentInset.top += height - headerHeight
        headerHeight = height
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
