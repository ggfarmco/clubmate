import SwiftUI
import UIKit
import UniformTypeIdentifiers

import CompanionKit
import ClubmateClient

/// The compact stack and the split view create different text views for the same page.
@MainActor
final class ComposerFocus {
    struct Field: Equatable {
        let page: ScreenRef
        let tab: CompanionTab?
        let id: String
    }

    private weak var editor: UITextView?
    private var active: Field?
    private var pending: (field: Field, text: String, selection: NSRange)?

    func began(_ view: UITextView, field: Field?) {
        editor = view
        active = field
        pending = nil
    }

    func cancelResize() { pending = nil }

    func beforeResize() {
        pending = nil
        guard let editor, editor.isFirstResponder, let active,
              editor.selectedRange.location != NSNotFound else { return }
        pending = (active, editor.text, editor.selectedRange)
    }

    func take(_ field: Field, text: String) -> NSRange? {
        guard let saved = pending, saved.field == field else { return nil }
        pending = nil
        // UIKit measures both ends in UTF-16. Equivalent strings can have different offsets.
        return saved.text.utf16.elementsEqual(text.utf16) ? saved.selection : nil
    }
}

struct ComposerTextView: UIViewRepresentable {
    @Binding var text: String
    let caret: ComposerCaret
    @Binding var focused: Bool
    let placeholder: String
    let enabled: Bool
    let pasteImage: (Data) -> Void
    var escape: (() -> Void)?
    var go: ((PaneArrow) -> Void)?

    var singleLineHeight = false
    /// Takes only the height that the page offers, at least one line.
    var fits = false
    var field: ComposerFocus.Field?
    @Environment(AppNavigation.self) private var navigation

    static let maxLines = 6

    static func limit(line: CGFloat, singleLine: Bool, room: CGFloat?) -> CGFloat {
        let lines = room.map { min(max(Int((max($0, 0) + 0.5) / line), 1), maxLines) } ?? maxLines
        return ceil(line * CGFloat(singleLine ? 1 : lines))
    }

    func makeUIView(context: Context) -> UITextView {
        // The caret of the page can come from the field of another session.
        (caret.offset, caret.selection) = (nil, nil)
        let view = ImagePastingTextView()
        view.font = .preferredFont(forTextStyle: .body)
        view.adjustsFontForContentSizeCategory = true
        view.backgroundColor = .clear
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.isScrollEnabled = false
        view.accessibilityIdentifier = "composer"
        view.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        view.delegate = context.coordinator
        view.pasteDelegate = context.coordinator
        view.pasteConfiguration = UIPasteConfiguration(acceptableTypeIdentifiers: (view.pasteConfiguration?.acceptableTypeIdentifiers ?? [UTType.plainText.identifier]) + [UTType.image.identifier])
        return view
    }

    func updateUIView(_ view: UITextView, context: Context) {
        context.coordinator.parent = self
        (view as? ImagePastingTextView)?.escape = escape
        (view as? ImagePastingTextView)?.go = go
        context.coordinator.updating = true
        defer { context.coordinator.updating = false }
        let replaced = view.text != text
        if replaced { view.text = text }
        if let requested = caret.requested {
            caret.requested = nil
            if Range(requested, in: view.text) != nil { view.selectedRange = requested }
        }
        if replaced { (caret.offset, caret.selection) = (Self.caret(of: view), view.selectedRange) }
        if view.isEditable != enabled {
            if view.isFirstResponder {
                // A focused field resigns when it stops being editable. Inside a SwiftUI update that re-enters the graph and hangs the app.
                DispatchQueue.main.async { view.isEditable = context.coordinator.parent.enabled }
            } else {
                view.isEditable = enabled
            }
        }
        view.textColor = enabled ? .label : .secondaryLabel
        view.accessibilityLabel = placeholder
        if focused != view.isFirstResponder {
            DispatchQueue.main.async {
                let wanted = context.coordinator.parent.focused
                if wanted && !view.isFirstResponder {
                    Self.focus(view, coordinator: context.coordinator)
                } else if !wanted && view.isFirstResponder {
                    view.resignFirstResponder()
                }
            }
        }
    }

    private static func focus(_ view: UITextView, coordinator: Coordinator) {
        let controller = sequence(first: view as UIResponder, next: \.next).lazy.compactMap { $0 as? UIViewController }.first
        guard let transition = controller?.transitionCoordinator else {
            view.becomeFirstResponder()
            return
        }
        transition.animate(alongsideTransition: nil) { _ in
            if coordinator.parent.focused, !view.isFirstResponder { view.becomeFirstResponder() }
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView view: UITextView, context: Context) -> CGSize? {
        let width = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? (view.bounds.width > 0 ? view.bounds.width : proposal.replacingUnspecifiedDimensions().width)
        let line = view.font?.lineHeight ?? 20
        let coordinator = context.coordinator
        let measure = Coordinator.Measure(text: view.text, line: line)
        if coordinator.measure != measure {
            coordinator.measure = measure
            coordinator.heights = [:]
        }
        let content = coordinator.heights[width] ?? view.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height
        coordinator.heights[width] = content
        // SwiftUI offers the field its own height again. The text measures a little less than its lines, so that offer must not cost a line.
        let offered = fits ? proposal.height.flatMap { $0 + 1 < content ? $0 : nil } : nil
        let limit = Self.limit(line: line, singleLine: singleLineHeight, room: offered)
        // SwiftUI asks for several heights in one pass, so under a limit the answer is not the height that the field gets.
        let scrolls = fits || content > limit
        if view.isScrollEnabled != scrolls { view.isScrollEnabled = scrolls }
        return CGSize(width: width, height: min(content, limit))
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(parent: self)
    }

    static func caret(of view: UITextView) -> Int? {
        guard let range = Range(view.selectedRange, in: view.text) else { return nil }
        return view.text.distance(from: view.text.startIndex, to: range.upperBound)
    }

    static func range(at caret: Int, in text: String) -> NSRange? {
        guard let at = text.index(text.startIndex, offsetBy: caret, limitedBy: text.endIndex) else { return nil }
        return NSRange(location: at.utf16Offset(in: text), length: 0)
    }

    final class Coordinator: NSObject, UITextViewDelegate, UITextPasteDelegate {
        struct Measure: Equatable {
            let text: String
            let line: CGFloat
        }

        var parent: ComposerTextView
        var updating = false
        var measure: Measure?
        var heights: [CGFloat: CGFloat] = [:]

        init(parent: ComposerTextView) {
            self.parent = parent
        }

        func textViewDidChange(_ view: UITextView) {
            guard !updating else { return }
            parent.text = view.text
        }

        func textViewDidChangeSelection(_ view: UITextView) {
            (parent.caret.offset, parent.caret.selection) = (ComposerTextView.caret(of: view), view.selectedRange)
        }

        func textViewDidBeginEditing(_ view: UITextView) {
            parent.navigation.composerFocus.began(view, field: parent.field)
            if !parent.focused { parent.focused = true }
        }

        func textViewDidEndEditing(_ view: UITextView) {
            if parent.focused { parent.focused = false }
        }

        func textPasteConfigurationSupporting(_ supporting: any UITextPasteConfigurationSupporting, transform item: any UITextPasteItem) {
            let provider = item.itemProvider
            guard !provider.hasItemConformingToTypeIdentifier(UTType.plainText.identifier),
                  let type = provider.registeredTypeIdentifiers.first(where: { UTType($0)?.conforms(to: .image) == true }) else {
                item.setDefaultResult()
                return
            }
            item.setNoResult()
            _ = provider.loadDataRepresentation(forTypeIdentifier: type) { data, _ in
                guard let data else { return }
                Task { @MainActor [weak self] in self?.parent.pasteImage(data) }
            }
        }
    }
}

@MainActor
final class ComposerCaret {
    var offset: Int?
    var selection: NSRange?
    var requested: NSRange?
}

final class ImagePastingTextView: UITextView {
    var escape: (() -> Void)?
    var go: ((PaneArrow) -> Void)?

    override var keyCommands: [UIKeyCommand]? {
        guard escape != nil, markedTextRange == nil, window?.rootViewController?.presentedViewController == nil else { return super.keyCommands }
        var keys = [UIKeyCommand(input: UIKeyCommand.inputEscape, modifierFlags: [], action: #selector(stepOut)), UIKeyCommand(input: "[", modifierFlags: .control, action: #selector(stepOut))]
        if go != nil { keys += PaneLadder.controlKeys.keys.map { UIKeyCommand(input: $0, modifierFlags: .control, action: #selector(goPane(_:))) } }
        for key in keys { key.wantsPriorityOverSystemBehavior = true }
        return keys + (super.keyCommands ?? [])
    }

    @objc private func stepOut() {
        escape?()
    }

    @objc private func goPane(_ command: UIKeyCommand) {
        guard let arrow = command.input.flatMap({ PaneLadder.controlKeys[$0] }) else { return }
        go?(arrow)
    }

    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        if action == #selector(paste(_:)), isEditable, UIPasteboard.general.hasImages { return true }
        return super.canPerformAction(action, withSender: sender)
    }
}
