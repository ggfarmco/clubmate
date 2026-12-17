import AppKit

@MainActor
final class CaretInk: NSObject {
    override init() {
        super.init()
        NotificationCenter.default.addObserver(self, selector: #selector(selectionChanged(_:)), name: NSTextView.didChangeSelectionNotification, object: nil)
    }

    func refresh() {
        for window in NSApplication.shared.windows { draw(in: window.firstResponder) }
    }

    @objc private func selectionChanged(_ note: Notification) {
        draw(in: note.object)
    }

    private func draw(in responder: Any?) {
        guard let view = responder as? NSTextView, view.isEditable else { return }
        view.insertionPointColor = NSColor(GhosttyApp.shared.theme.accentInk)
    }
}
