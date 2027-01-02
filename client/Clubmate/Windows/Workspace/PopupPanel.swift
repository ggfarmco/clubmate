import AppKit
import SwiftUI
import WebKit

import ClubmateClient
import ClubmateDocument
import ClubmateKit

extension View {
    func slotPopup(_ session: WorkspaceSession) -> some View {
        modifier(SlotPopup(session: session))
    }
}

private struct SlotPopup: ViewModifier {
    let session: WorkspaceSession

    @Environment(AppModel.self) private var app
    @Environment(\.focusRouter) private var router
    @Environment(\.paneCovered) private var covered
    @State private var presentation = PopupPresentation()
    @State private var responder = PopupResponder()

    private var shown: Bool { presentation.slot != nil && !session.popupPoppedOut && !session.popupHidden }

    func body(content: Content) -> some View {
        content
            // The page under the panel can still have the focus, and Esc is not for it.
            .environment(\.paneCovered, covered || shown)
            .background(ResponderAnchor(responder: responder))
            .overlay {
                if let slot = presentation.slot, shown {
                    PopupPanel(session: session, slot: slot, active: session.overlay == nil) { [session] action in
                        switch action {
                        case .popOut: popOut()
                        case .close: session.closePopup()
                        case .switchFocus: session.switchPopupFocus()
                        case .resetZoom, .previousThread, .nextThread, .threads, .find: break
                        }
                    }
                }
            }
            .onChange(of: session.popup, initial: true) { _, current in
                apply(presentation.update(current))
            }
            .onChange(of: session.screens?.docOpens) { old, _ in
                if old != nil, presentation.slot != nil { apply(.switched(ScreenSlot.doc)) }
            }
            .onChange(of: session.popupFocusRequest) { switchFocus() }
            .onChange(of: router?.pending) { _, pending in
                guard session.popupHidden, let slot = presentation.slot, pending?.slot == slot else { return }
                responder.remember()
                session.popupHidden = false
            }
    }

    private func apply(_ change: PopupPresentation.Change?) {
        switch change {
        case .opened(let slot):
            responder.remember()
            if session.popupPoppedOut { return host.show() }
            router?.request(slot)
        case .switched(let slot):
            if session.popupPoppedOut { return host.show() }
            if session.popupHidden {
                responder.remember()
                session.popupHidden = false
            }
            router?.request(slot)
        case .closed:
            session.popupZoom.apply(.fit)
            session.popupFind.hide()
            if session.popupPoppedOut { return host.hide() }
            if session.popupHidden { return session.popupHidden = false }
            returnFocus()
        case nil:
            break
        }
    }

    private func switchFocus() {
        guard let slot = presentation.slot else { return }
        if session.popupPoppedOut {
            guard host.isKey else {
                responder.remember()
                return host.show()
            }
            responder.anchor?.window?.makeKeyAndOrderFront(nil)
            return returnFocus()
        }
        if session.popupHidden {
            responder.remember()
            session.popupHidden = false
            router?.request(slot)
        } else {
            session.popupHidden = true
            returnFocus()
        }
    }

    private func popOut() {
        session.popupPoppedOut = true
        returnFocus()
        host.show()
    }

    private func returnFocus() {
        guard !responder.restore(), let store = session.store else { return }
        store.focusPlace()
    }

    private var host: PopupWindowHost {
        if let host = session.popupHost { return host }
        let host = PopupWindowHost(session: session, app: app)
        session.popupHost = host
        return host
    }
}

enum PopupAction: String {
    case popOut
    case close
    case switchFocus
    case resetZoom
    case previousThread
    case nextThread
    case threads
    case find
}

struct PopupPanel: View {
    let session: WorkspaceSession
    let slot: String
    let active: Bool
    let perform: @MainActor (PopupAction) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        GeometryReader { proxy in
            ZStack {
                Color.black.opacity(theme.isDark ? 0.45 : 0.25)
                    .contentShape(Rectangle())
                    .onTapGesture { perform(.close) }
                PopupContent(session: session, slot: slot, poppedOut: false, keyed: active, perform: perform)
                    .frame(width: proxy.size.width * 0.8, height: proxy.size.height * 0.8)
                    .background(theme.background)
                    .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
                    .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).stroke(theme.borderStrong, lineWidth: 1))
                    .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
            }
        }
        .keyMonitor(active: active) { event in
            Self.handle(event, session: session, slot: slot, perform: perform)
        }
        .modifier(PopupFocus(slot: slot))
        .transition(.opacity)
    }

    private static let laterKey = KeyCombo(AppShortcuts.laterInDoc.key)

    static func handle(_ event: NSEvent, session: WorkspaceSession, slot: String, perform: (PopupAction) -> Void) -> Bool {
        let zoom = session.popupZoom, find = session.popupFind
        if laterKey?.fires(on: event) == true, session.popupThreads.later(isHeld: event.isARepeat) { return true }
        let flags = event.modifierFlags
        let key = PopupKeys.key(
            keyCode: event.keyCode, characters: event.charactersIgnoringModifiers,
            command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift),
            document: session.popupTree(slot)?.hasPageDocument == true, lightbox: zoom.lightbox, finding: find.visible, leaving: session.popupThreads.takesEscape
        )
        switch key {
        case .close: perform(.close)
        case .switchFocus: perform(.switchFocus)
        case .zoomIn: zoom.apply(.zoomIn)
        case .zoomOut: zoom.apply(.zoomOut)
        case .zoomReset: zoom.apply(.fit)
        case .find: find.show()
        case .findNext: Task { await find.next() }
        case .findPrevious: Task { await find.previous() }
        case .closeFind: find.hide()
        case .leave: return session.popupThreads.leave(from: event.window?.firstResponder)
        case nil: return false
        }
        return true
    }
}

struct PopupContent: View {
    let session: WorkspaceSession
    let slot: String
    let poppedOut: Bool
    var keyed = true
    let perform: @MainActor (PopupAction) -> Void

    @Environment(\.theme) private var theme
    @State private var measured: CGFloat?

    private var zoom: DocumentZoom { session.popupZoom }
    private var find: DocumentFind { session.popupFind }
    private var threads: DocumentThreads { session.popupThreads }
    private var paged: Bool { session.popupTree(slot)?.hasPageDocument == true }

    var body: some View {
        content
            .environment(\.headerTrailingInset, measured ?? chromeWidth)
            .environment(\.documentZoom, zoom)
            .environment(\.documentFind, find)
            .environment(\.documentThreads, threads)
            .overlay(alignment: .topTrailing) {
                HStack(spacing: theme.spacing.s) {
                    ForEach(buttons, id: \.id) { button in
                        if button.id == PopupAction.threads.rawValue {
                            DocumentThreadsButton(threads: threads)
                        } else {
                            SDUINodeView(node: button)
                                .environment(\.buttonKeyHint, button.id == PopupAction.resetZoom.rawValue ? Self.resetZoomHint : nil)
                        }
                    }
                }
                .padding(.horizontal, theme.gutter)
                .padding(.vertical, theme.spacing.l)
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { measured = $0 }
                .environment(\.sduiDispatch, dispatch)
                .padding(.top, stripped ? ScreenStopStrip.height(theme) : 0)
            }
    }

    private var stripped: Bool {
        guard let seat = session.screens?.seat(slot), let doc = seat.drawn, doc.tree != nil else { return false }
        if case .stopped = doc.status { return true }
        return seat.refusal != nil
    }

    @ViewBuilder private var content: some View {
        if let screens = session.screens { DocPane(screens: screens, keyed: keyed) }
    }

    private var buttons: [SDUINode] {
        var buttons: [SDUINode] = []
        if zoom.scale != 1, paged {
            buttons.append(SDUINode(type: "button", id: PopupAction.resetZoom.rawValue, props: ["label": .string("\(Int((zoom.scale * 100).rounded()))%"), "variant": .string("ghost")]))
        }
        if paged, threads.isHere {
            buttons.append(Self.button(.previousThread, label: "Previous thread", icon: "chevron.up", shortcut: nil, disabled: threads.count == 0))
            buttons.append(Self.button(.nextThread, label: "Next thread", icon: "chevron.down", shortcut: nil, disabled: threads.count == 0))
            buttons.append(SDUINode(type: "button", id: PopupAction.threads.rawValue))
        }
        if paged { buttons.append(Self.button(.find, label: "Find", icon: "magnifyingglass", shortcut: "cmd+f")) }
        // A page that only says that the document is gone needs no window.
        if !poppedOut, session.popupTree(slot)?.type != "empty" { buttons.append(Self.button(.popOut, label: "Pop out", icon: "rectangle.portrait.on.rectangle.portrait", shortcut: Self.popOutKey)) }
        buttons.append(Self.button(.close, label: "Close", icon: "xmark", shortcut: nil))
        return buttons
    }

    private var chromeWidth: CGFloat {
        CGFloat(buttons.count) * (theme.control + theme.spacing.s) + theme.gutter
    }

    private var dispatch: SDUIDispatch {
        let perform = perform
        let zoom = zoom
        let find = find
        let threads = threads
        return SDUIDispatch(slot: slot, workspaceID: session.workspaceID, sink: { event in
            await MainActor.run {
                switch PopupAction(rawValue: event.nodeId) {
                case .resetZoom: zoom.apply(.fit)
                case .find: find.show()
                case .previousThread: threads.step(-1)
                case .nextThread: threads.step(1)
                case let action?: perform(action)
                case nil: break
                }
            }
            return .success(.null)
        })
    }

    static let popOutKey = "cmd+shift+o"
    static let resetZoomHint = "⌘0"

    private static func button(_ action: PopupAction, label: String, icon: String, shortcut: String?, disabled: Bool = false) -> SDUINode {
        var props: [String: JSONValue] = ["label": .string(label), "icon": .string(icon), "variant": .string("ghost"), "iconOnly": .bool(true)]
        if disabled { props["disabled"] = .bool(true) }
        if let shortcut { props["shortcut"] = .string(shortcut) }
        return SDUINode(type: "button", id: action.rawValue, props: props)
    }
}

private struct DocPane: View {
    let screens: WorkspaceScreens
    let keyed: Bool

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private static let back = "docs/back"

    private var showsPaths: Bool { app.hosts.host(screens.key)?.showsPaths == true }

    var body: some View {
        let steps = screens.steps("docs")
        let settings = app.settings
        let font = PaneFont.key(slot: ScreenSlot.doc, composer: false)
        ScreenPane(screens: screens, slot: ScreenSlot.doc, keyed: keyed, change: { steps.count > 2 ? Self.reheaded($0) : $0 }, own: { event in
            guard event.nodeId == Self.back, let doc = screens.doc else { return false }
            screens.leave(doc)
            return true
        }) {
            if screens.seat(ScreenSlot.doc).isGone {
                EmptyNodeView(node: SDUINode(type: "empty", props: ["text": .string("File no longer exists"), "icon": .string("doc.questionmark"), "hint": .string(showsPaths ? screens.doc?.params["path"] ?? "" : "")]))
            } else {
                EmptyNodeView(text: "")
            }
        }
        .environment(\.theme, theme.interface(family: settings.paneFontFamily(font), fallback: settings.paneFallbackFamily(font), size: settings.paneFontSize(font)).stepped(PaneFont.typeStep(slot: ScreenSlot.doc)))
    }

    private static func reheaded(_ tree: SDUINode) -> SDUINode {
        tree.replacingFirst("header") { header in
            var header = header
            header.props["back"] = .object(["id": .string(back), "label": .string("Back"), "action": .string("back")])
            return header
        }
    }
}

private struct PopupFocus: ViewModifier {
    let slot: String

    @Environment(\.focusRouter) private var router
    @State private var anchor = PopupFocusAnchor.Box()

    func body(content: Content) -> some View {
        content
            .background(PopupFocusAnchor(box: anchor))
            .onFocusPending(router, initial: true) { claim() }
            .onChange(of: slot) { claim() }
    }

    private func claim() {
        guard router?.take(slot) == true else { return }
        anchor.focus()
    }
}

private struct PopupFocusAnchor: NSViewRepresentable {
    @MainActor
    final class Box {
        weak var view: AnchorView?

        func focus() {
            guard let view else { return }
            DispatchQueue.main.async { view.focusContent() }
        }
    }

    final class AnchorView: NSView {
        override var acceptsFirstResponder: Bool { true }

        func focusContent() {
            guard let window, let root = window.contentView else { return }
            let frame = convert(bounds, to: nil)
            let document = root.descendants(WKWebView.self).first { frame.contains($0.convert($0.bounds, to: nil)) }
            window.makeFirstResponder(document ?? self)
        }
    }

    let box: Box

    func makeNSView(context: Context) -> AnchorView {
        let view = AnchorView()
        box.view = view
        return view
    }

    func updateNSView(_ view: AnchorView, context: Context) {
        box.view = view
    }
}

@MainActor
final class PopupResponder {
    weak var anchor: NSView?
    private weak var saved: NSResponder?

    func remember() {
        saved = anchor?.window?.firstResponder
    }

    func restore() -> Bool {
        defer { saved = nil }
        guard let window = anchor?.window, let view = saved as? NSView, view.window === window, view !== window.contentView else { return false }
        return window.makeFirstResponder(view)
    }
}

private struct ResponderAnchor: NSViewRepresentable {
    let responder: PopupResponder

    func makeNSView(context: Context) -> NSView {
        let view = NSView()
        responder.anchor = view
        return view
    }

    func updateNSView(_ view: NSView, context: Context) {
        responder.anchor = view
    }
}

extension NSView {
    func descendants<View: NSView>(_ type: View.Type) -> [View] {
        subviews.flatMap { subview in (subview as? View).map { [$0] } ?? subview.descendants(type) }
    }
}
