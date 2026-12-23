import SwiftUI
import UIKit

import CompanionKit

struct CaptureKeys {
    let send: () -> Void
    let move: (Int) -> Void
    let nextBoard: () -> Void
    let close: () -> Void
}

struct CaptureTextView: UIViewRepresentable {
    let sender: CaptureSender
    let locked: Bool
    let keys: CaptureKeys

    func makeUIView(context: Context) -> CaptureUITextView {
        let view = CaptureUITextView()
        view.font = .preferredFont(forTextStyle: .title3)
        view.adjustsFontForContentSizeCategory = true
        view.backgroundColor = .clear
        view.textColor = .label
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.alwaysBounceVertical = false
        view.accessibilityIdentifier = "capture.text"
        view.accessibilityLabel = "Write or dictate a thought"
        view.delegate = context.coordinator
        return view
    }

    func updateUIView(_ view: CaptureUITextView, context: Context) {
        let coordinator = context.coordinator
        coordinator.parent = self
        view.keys = keys
        let text = sender.model.text
        guard view.text != text else { return }
        coordinator.updating = true
        defer { coordinator.updating = false }
        view.text = text
        view.selectedRange = sender.caret.flatMap { ComposerTextView.range(at: $0, in: text) } ?? NSRange(location: text.utf16.count, length: 0)
        view.scrollRangeToVisible(view.selectedRange)
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(parent: self)
    }

    final class Coordinator: NSObject, UITextViewDelegate {
        var parent: CaptureTextView
        var updating = false

        init(parent: CaptureTextView) {
            self.parent = parent
        }

        func textView(_ view: UITextView, shouldChangeTextIn range: NSRange, replacementText text: String) -> Bool {
            !parent.locked
        }

        func textViewDidChange(_ view: UITextView) {
            guard !updating else { return }
            parent.sender.caret = ComposerTextView.caret(of: view)
            parent.sender.model.text = view.text
        }

        func textViewDidChangeSelection(_ view: UITextView) {
            guard !updating else { return }
            parent.sender.caret = ComposerTextView.caret(of: view)
        }
    }
}

final class CaptureUITextView: UITextView {
    var keys: CaptureKeys?

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if window != nil { becomeFirstResponder() }
    }

    override var keyCommands: [UIKeyCommand]? {
        guard keys != nil, markedTextRange == nil else { return super.keyCommands }
        let own = [
            UIKeyCommand(input: "\r", modifierFlags: [], action: #selector(sendKey)),
            UIKeyCommand(input: "\t", modifierFlags: [], action: #selector(nextKey)),
            UIKeyCommand(input: "\t", modifierFlags: .shift, action: #selector(previousKey)),
            UIKeyCommand(input: "b", modifierFlags: .alternate, action: #selector(boardKey)),
            UIKeyCommand(input: UIKeyCommand.inputEscape, modifierFlags: [], action: #selector(closeKey)),
        ]
        for key in own { key.wantsPriorityOverSystemBehavior = true }
        return own + (super.keyCommands ?? [])
    }

    @objc private func sendKey() { keys?.send() }
    @objc private func nextKey() { keys?.move(1) }
    @objc private func previousKey() { keys?.move(-1) }
    @objc private func boardKey() { keys?.nextBoard() }
    @objc private func closeKey() { keys?.close() }
}
