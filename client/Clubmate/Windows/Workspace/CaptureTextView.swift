import AppKit
import SwiftUI

import ClubmateKit

final class CaptureOverlayView: CaptureTextView, OverlayField {
    weak var previous: NSView?
    var previousSelection: NSRange?
    let autofocus = true

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard let window else { return }
        OverlayFocus.take(self, in: window)
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil { OverlayFocus.giveBack(self) }
        super.viewWillMove(toWindow: newWindow)
    }
}

class CaptureTextView: NSTextView {
    var onKey: ((NSEvent) -> Bool)?
    var onHeight: ((CGFloat) -> Void)?
    var onFocus: ((Bool) -> Void)?
    var wantsFocus = false

    func takeFocus() {
        guard wantsFocus, let window else { return }
        wantsFocus = false
        window.makeFirstResponder(self)
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        takeFocus()
    }

    override func becomeFirstResponder() -> Bool {
        let accepted = super.becomeFirstResponder()
        if accepted { onFocus?(true) }
        return accepted
    }

    override func resignFirstResponder() -> Bool {
        let accepted = super.resignFirstResponder()
        if accepted { onFocus?(false) }
        return accepted
    }

    override func keyDown(with event: NSEvent) {
        if !hasMarkedText(), onKey?(event) == true { return }
        super.keyDown(with: event)
    }

    override func setFrameSize(_ newSize: NSSize) {
        super.setFrameSize(newSize)
        report()
    }

    func report() {
        guard let layoutManager, let textContainer else { return }
        layoutManager.ensureLayout(for: textContainer)
        onHeight?(layoutManager.usedRect(for: textContainer).height)
    }
}

struct CaptureTextArea: NSViewRepresentable {
    let field: CaptureField
    let lineHeight: CGFloat
    let overlay: Bool
    let focus: Int
    let focused: (Bool) -> Void
    let key: (NSEvent, CaptureTextView) -> Bool
    let height: (CGFloat) -> Void

    @Environment(\.theme) private var theme

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func makeNSView(context: Context) -> NSScrollView {
        let storage = NSTextStorage(), layout = NSLayoutManager(), container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        let view = overlay ? CaptureOverlayView(frame: .zero, textContainer: container) : CaptureTextView(frame: .zero, textContainer: container)
        view.isRichText = false
        view.allowsUndo = true
        view.drawsBackground = false
        view.textContainerInset = .zero
        view.isVerticallyResizable = true
        view.isHorizontallyResizable = false
        view.autoresizingMask = .width
        view.minSize = .zero
        view.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: .greatestFiniteMagnitude)
        view.isAutomaticQuoteSubstitutionEnabled = false
        view.isAutomaticDashSubstitutionEnabled = false
        view.isAutomaticTextReplacementEnabled = false
        view.delegate = context.coordinator
        view.onKey = { [weak coordinator = context.coordinator, weak view] event in
            guard let view else { return false }
            return coordinator?.parent.key(event, view) == true
        }
        view.onHeight = { [weak coordinator = context.coordinator] height in
            DispatchQueue.main.async { coordinator?.parent.height(height) }
        }
        view.onFocus = { [weak coordinator = context.coordinator] focused in
            DispatchQueue.main.async { coordinator?.parent.focused(focused) }
        }
        let scroll = NSScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.scrollerStyle = .overlay
        scroll.documentView = view
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        context.coordinator.parent = self
        guard let view = scroll.documentView as? CaptureTextView else { return }
        style(view)
        if context.coordinator.focus != focus {
            context.coordinator.focus = focus
            view.wantsFocus = true
            DispatchQueue.main.async { [weak view] in view?.takeFocus() }
        }
        guard view.string != field.text, !view.hasMarkedText() else { return }
        view.string = field.text
        view.undoManager?.removeAllActions()
        let text = field.text
        let caret = text.index(text.startIndex, offsetBy: min(max(field.caret, 0), text.count))
        view.setSelectedRange(NSRange(location: caret.utf16Offset(in: text), length: 0))
        view.scrollRangeToVisible(view.selectedRange())
        view.report()
    }

    private func style(_ view: CaptureTextView) {
        let font = theme.nsFont(size: theme.uiSize + 1, bold: false)
        guard view.font != font || view.textColor != NSColor(theme.foreground) else { return }
        let paragraph = NSMutableParagraphStyle()
        paragraph.minimumLineHeight = lineHeight
        paragraph.maximumLineHeight = lineHeight
        let attributes: [NSAttributedString.Key: Any] = [
            .font: font, .foregroundColor: NSColor(theme.foreground), .paragraphStyle: paragraph,
            .baselineOffset: max(lineHeight - (font.ascender - font.descender), 0) / 2,
        ]
        view.font = font
        view.textColor = NSColor(theme.foreground)
        view.insertionPointColor = NSColor(theme.accent)
        view.defaultParagraphStyle = paragraph
        view.typingAttributes = attributes
        view.textStorage?.setAttributes(attributes, range: NSRange(location: 0, length: (view.string as NSString).length))
        view.report()
    }

    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        var parent: CaptureTextArea
        var focus = 0

        init(_ parent: CaptureTextArea) {
            self.parent = parent
        }

        func textDidChange(_ notification: Notification) {
            guard let view = notification.object as? CaptureTextView else { return }
            parent.field.text = view.string
            keepCaret(view)
            view.report()
        }

        func textViewDidChangeSelection(_ notification: Notification) {
            guard let view = notification.object as? CaptureTextView, view.string == parent.field.text else { return }
            keepCaret(view)
        }

        private func keepCaret(_ view: CaptureTextView) {
            let text = view.string
            let end = String.Index(utf16Offset: view.selectedRange().upperBound, in: text)
            let caret = text.distance(from: text.startIndex, to: end)
            if parent.field.caret != caret { parent.field.caret = caret }
            let selected = Range(view.selectedRange(), in: text).map { text[$0].count } ?? 0
            if parent.field.selected != selected { parent.field.selected = selected }
        }
    }
}
