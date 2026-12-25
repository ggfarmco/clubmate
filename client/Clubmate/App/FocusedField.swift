import AppKit

import ClubmateDocument
import ClubmateKit

@MainActor
struct FocusedField {
    let kind: DictationTarget.Field
    let page: DocumentField?
    private(set) weak var window: NSWindow?
    private(set) weak var text: NSTextView?
    private(set) weak var owner: NSView?

    init(in window: NSWindow?) {
        self.window = window
        let responder = window?.firstResponder
        page = DocumentField(focused: responder)
        let text = responder as? NSTextView
        self.text = text
        owner = page?.view ?? Self.owner(of: responder)
        if let page {
            kind = .ask(document: page.document, key: page.key)
        } else if let text {
            kind = owner is NSSecureTextField || text.className.contains("Secure") ? .password : text.isEditable ? .text : .readOnly
        } else {
            kind = .none
        }
    }

    static func owner(of responder: NSResponder?) -> NSView? {
        if let text = responder as? NSTextView, text.isFieldEditor, let owner = text.delegate as? NSView { return owner }
        return responder as? NSView
    }

    func target(in session: WorkspaceSession?) -> DictationTarget {
        DictationTarget.pick(kind, quick: text is CaptureTextView, composer: composer(in: session), conversing: session?.voice.ownsConversation == true)
    }

    func isSame(as other: FocusedField) -> Bool {
        kind == other.kind && owner != nil && owner === other.owner && window === other.window
    }

    var hasSelection: Bool {
        (text?.selectedRange().length ?? 0) > 0
    }

    var frame: NSRect? {
        guard let view = text.flatMap({ $0.isFieldEditor ? owner : $0.enclosingScrollView }) ?? owner else { return nil }
        return Self.screen(view.visibleRect.intersection(view.bounds), of: view)
    }

    static func screen(_ rect: NSRect, of view: NSView) -> NSRect? {
        view.window?.convertToScreen(view.convert(rect, to: nil))
    }

    private func composer(in session: WorkspaceSession?) -> String? {
        guard let text, !text.isFieldEditor, window?.isSettings == false, let drafts = session?.store?.drafts, let id = drafts.focused,
              text.hasMarkedText() || text.string == drafts.model(for: id).text else { return nil }
        return id
    }
}

extension NSWindow {
    var isSettings: Bool { identifier?.rawValue.hasPrefix("com_apple_SwiftUI_Settings") == true }
}

extension NSTextView {
    func settleCorrection() async {
        NSSpellChecker.shared.dismissCorrectionIndicator(for: self)
        try? await Task.sleep(for: .milliseconds(30))
    }

    func replaceSelection(dictated: String) {
        if hasMarkedText() { unmarkText() }
        let range = selectedRange()
        let whole = string as NSString
        let words = isFieldEditor ? dictated.split(whereSeparator: \.isNewline).joined(separator: " ") : dictated
        let piece = Dictation.piece(words, after: whole.substring(to: range.location).last, before: whole.substring(from: NSMaxRange(range)).first)
        breakUndoCoalescing()
        insertText(piece, replacementRange: range)
        breakUndoCoalescing()
        scrollRangeToVisible(selectedRange())
    }
}

@MainActor
private final class DictationHold {
    let target: DictationTarget
    private(set) weak var window: NSWindow?
    private(set) var place: FocusedField?
    var spot: DocumentSpot?
    private weak var session: WorkspaceSession?

    init(_ target: DictationTarget, in session: WorkspaceSession?) {
        self.target = target
        self.session = session
        let window = NSApp.keyWindow
        self.window = window
        let place = FocusedField(in: window)
        self.place = place.target(in: session) == target ? place : nil
    }

    var field: FocusedField? {
        guard let window, let place, !(NSApp.isActive && NSApp.keyWindow.map { $0 !== window } == true) else { return nil }
        let now = FocusedField(in: window)
        if case .composer(let id) = target, case .composer(let other) = now.target(in: session) {
            guard ComposerDrafts.session(of: id) == ComposerDrafts.session(of: other) else { return nil }
            self.place = now
            return now
        }
        return now.isSame(as: place) && now.target(in: session) == target ? now : nil
    }

    func frame() async -> NSRect? {
        if case .composer = target, field == nil { return nil }
        guard let place else { return nil }
        guard let page = place.page else { return place.frame }
        guard let found = await page.spot() else { return nil }
        spot = found
        return FocusedField.screen(found.rect, of: page.view)
    }
}

@MainActor
final class DictationDesk: DictationFields {
    private weak var session: WorkspaceSession?
    private var hold: DictationHold?

    init(session: WorkspaceSession) {
        self.session = session
    }

    var focused: DictationTarget {
        FocusedField(in: NSApp.keyWindow).target(in: session)
    }

    var held: Bool {
        hold?.field != nil
    }

    var replaces: Bool {
        hold?.spot?.selected ?? hold?.place?.hasSelection ?? false
    }

    func hold(_ target: DictationTarget) {
        let hold = DictationHold(target, in: session)
        self.hold = hold
        guard target != .quickField, let voice = session?.voice else { return }
        DictationBubble.shared.show(.voice(voice), over: hold.window) { await hold.frame() }
    }

    func insert(_ text: String, send: Bool) async -> Bool {
        guard let hold else { return false }
        if let page = hold.field?.page {
            guard let spot = await page.spot(), self.hold === hold, hold.field != nil else { return false }
            return await page.insert(Dictation.piece(text, after: spot.before.last, before: spot.after.first))
        }
        await hold.field?.text?.settleCorrection()
        guard self.hold === hold else { return false }
        guard let field = hold.field, let view = field.text else {
            guard hold.target == .quickField, let session else { return false }
            session.capture.insert(text)
            return true
        }
        let target = field.target(in: session)
        view.replaceSelection(dictated: text)
        if send, case .composer(let id) = target { session?.store?.drafts.model(for: id).requestSubmit() }
        return true
    }
}
