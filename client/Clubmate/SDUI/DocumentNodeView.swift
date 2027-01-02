import AppKit
import SwiftUI
import WebKit

import ClubmateClient
import ClubmateDocument
import ClubmateKit

extension EnvironmentValues {
    @Entry var documentZoom: DocumentZoom?
    @Entry var documentFind: DocumentFind?
    @Entry var chatColumnShown = false
}

struct DocumentNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.documentZoom) private var zoom
    @Environment(\.documentFind) private var find
    @Environment(\.chatColumnShown) private var chatShown
    @Environment(\.focusRouter) private var router
    @Environment(\.decisionDesk) private var desk
    @Environment(AppModel.self) private var app
    @Environment(\.chatScreen) private var screen
    @State private var ask = DocumentAsk()
    @State private var review = ReviewFeed()

    private var kind: DocumentKind {
        node.string("kind").flatMap(DocumentKind.init(rawValue:)) ?? .markdown
    }

    private var asks: Bool {
        kind == .ask
    }

    private var content: DocumentContent {
        DocumentContent(path: node.string("path") ?? "", html: node.string("html") ?? "", rev: Int(node.props["rev"]?.numberValue ?? 0), anchor: asks ? nil : node.string("anchor"), kind: kind, remote: !(node.bool("offline") ?? false), ask: asks ? askState : nil, sum: node.props["review"]?["sum"]?.stringValue)
    }

    private var fit: Bool {
        node.string("size") == "fit"
    }

    private var documentTheme: DocumentTheme {
        var document = theme.document
        document.inset = theme.gutter
        document.chat = chatShown
        document.dock = asks
        document.column = node.props["column"]?.numberValue
        document.sheet = document.column == nil ? nil : ChatSheet.css(theme)
        return document
    }

    private var placeKey: String {
        "\(dispatch.workspaceID)\n\(dispatch.slot)\n\(node.id ?? "")"
    }

    var body: some View {
        let latest = content
        let content = review.hold.version(of: latest)
        // A page with no live screen has one version only.
        let isLive = screen.map { $0.model.status == .live } ?? true
        let key = placeKey
        DocumentWebView(content: content, theme: documentTheme, size: fit ? .fit : .fill, zoom: fit ? nil : zoom, find: fit ? nil : find, place: fit ? nil : DocumentPlaces.shared.place(key, for: content), onPlace: fit ? nil : { DocumentPlaces.shared.save(key, for: content, y: $0) }, onAsk: asks ? { answer($0) } : nil, ask: asks ? ask : nil, review: node.props["review"] == nil ? nil : review.page, typed: asks ? typed : [], menuItem: menuItem) { link in
            open(link)
        }
        .modifier(DocumentReviewHost(node: node, feed: review))
        .onChange(of: DocumentReviewHold.Turn(content, latest: latest, isLive: isLive), initial: true) {
            review.hold.drew(content, latest: latest, isLive: isLive, on: review.page)
        }
        .frame(maxWidth: .infinity, maxHeight: fit ? nil : .infinity)
        .background {
            if asks { PaneMarker(slot: AskDocFocus.marker) }
        }
        .onAppear {
            guard asks else { return }
            AskPages.shared.show(ask, workspace: dispatch.workspaceID, slot: dispatch.slot)
            takeFocus()
            moveToAnchor(key)
        }
        .onFocusPending(router, initial: true) {
            if asks, router?.take(dispatch.slot) == true { takeFocus() }
        }
        .onChange(of: desk?.takes) {
            if asks { takeFocus() }
        }
        .onChange(of: AskAnchor(node)) {
            if asks { moveToAnchor(key) }
        }
        .keyMonitor(active: DocumentAsk.rejects(content.ask)) { event in
            guard AskDocFocus.rejects(event) else { return false }
            ask.menu("reject")
            return true
        }
        .overlay(alignment: .topTrailing) {
            if !fit, let find, find.visible {
                DocumentFindBar(find: find)
                    .padding(.trailing, theme.gutter)
                    .padding(.top, theme.spacing.s)
            }
        }
    }

    private var menuItem: DocumentMenuItem? {
        guard node.askPerson != nil, !review.hold.hasAuthor else { return nil }
        return DocumentMenuItem(title: SDUIAskPerson.label, icon: SDUIAskPerson.icon) { [node, dispatch] quote in dispatch.askPerson(node, quote: quote) }
    }

    private func takeFocus() {
        if desk?.takes != false { ask.takeFocus() }
    }

    private func moveToAnchor(_ key: String) {
        guard let anchor = AskAnchor(node), AskAnchor.moved[key] != anchor else { return }
        AskAnchor.moved[key] = anchor
        ask.focus(anchor.block, urgent: true)
    }

    private var typed: [String] {
        (node.props["typedEdits"]?.objectValue ?? [:]).values.compactMap(\.stringValue)
    }

    private var askState: String? {
        guard let id = node.id, let raw = node.string("ask"),
              let ref = screen?.model.ref,
              var body = (try? JSONDecoder().decode(JSONValue.self, from: Data(raw.utf8)))?.objectValue,
              body["readOnly"]?.boolValue != true else { return node.string("ask") }
        let edits = node.props["draftEdits"]?.objectValue ?? [:]
        let queued = app.hosts.queue(dispatch.workspaceID).filter { $0.act.node == id && $0.act.route == ref.route && ($0.act.params ?? [:]) == ref.params }
        guard !queued.isEmpty || !edits.isEmpty else { return raw }
        body["queuedEdits"] = .array(queued.compactMap { DocumentEdit(id, $0.act.value?.stringValue)?.event })
        body["localEdits"] = .array(edits.keys.sorted().compactMap { DocumentEdit(id, edits[$0]?.stringValue)?.event })
        let encoder = JSONEncoder()
        encoder.outputFormatting = .sortedKeys
        return (try? encoder.encode(body)).map { String(decoding: $0, as: UTF8.self) } ?? raw
    }

    private func answer(_ json: String) {
        if let event = try? JSONDecoder().decode(AskCopy.self, from: Data(json.utf8)), event.op == "copy" {
            return Clipboard.copy(event.text ?? "")
        }
        let edit = node.id.flatMap { DocumentEdit($0, json) }
        if let edit, edit.isTyped {
            screen?.model.set(edit.key, edit.isDropped ? .null : .string(json))
            return
        }
        if let model = screen?.model, let id = node.id, asks {
            let op = (try? JSONDecoder().decode(AskCopy.self, from: Data(json.utf8)))?.op
            let action = op == "comment" ? "submit" : (op == "note" || op == "docNote" ? "tap" : "change")
            if let edit { model.set(edit.key, .string(json)) }
            ask.post(json) {
                model.send(node: id, action: action, value: .string(json))
                return action != "change" || model.status == .live
            }
            return
        }
        ask.post(json) {
            await withCheckedContinuation { reply in
                dispatch(node, .named(node.string("action") ?? "ask", .string(json))) { reply.resume(returning: $0) }
            }
        }
    }

    private func open(_ link: DocumentLink) {
        switch link {
        case .doc(let path, let anchor):
            dispatch(node, .named("openDoc", .string(anchor.map { "\(path)#\($0)" } ?? path)))
        case .file(let path):
            dispatch(node, .named("openFile", .string(path)))
        case .external(let url):
            NSWorkspace.shared.open(url)
        case .anchor, .ignore:
            break
        }
    }
}

@MainActor
final class AskPages {
    static let shared = AskPages()

    private final class Shown {
        weak var ask: DocumentAsk?

        init(_ ask: DocumentAsk) { self.ask = ask }
    }

    private var pages: [String: Shown] = [:]

    func show(_ ask: DocumentAsk, workspace: String, slot: String) {
        pages = pages.filter { $0.value.ask != nil }
        pages["\(workspace)\n\(slot)"] = Shown(ask)
    }

    func page(workspace: String, slot: String) -> DocumentAsk? {
        pages["\(workspace)\n\(slot)"]?.ask
    }
}

private struct AskCopy: Decodable {
    let op: String
    let text: String?
}

@MainActor
enum AskDocFocus {
    static let marker = "ask-doc-page"

    static func owns(_ responder: NSResponder?) -> Bool {
        var view = responder as? NSView
        while let current = view {
            if current is WKWebView { return PaneMarker.holds(marker, current) }
            view = current.superview
        }
        return false
    }

    static func rejects(_ event: NSEvent) -> Bool {
        let responder = event.window?.firstResponder
        let chord = event.modifierFlags.intersection([.command, .control, .option, .shift])
        return event.keyCode == 7 && chord == .option && !owns(responder) && !(responder is NSText)
    }

    static func passes(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags
        return AskDocKeys.host(keyCode: event.keyCode, command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift))
    }
}

struct DocumentFindBar: View {
    let find: DocumentFind

    @Environment(\.theme) private var theme
    @State private var text = ""

    var body: some View {
        HStack(spacing: theme.spacing.s) {
            Image(systemName: "magnifyingglass")
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
            PaletteField(text: $text, placeholder: "Find", move: step, submit: { step(1) }, cancel: find.hide, fontSize: theme.uiSize)
                .id(find.focusRequest)
                .frame(width: 180, height: theme.control)
            Text(count)
                .font(theme.uiSmall)
                .monospacedDigit()
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .fixedSize()
            FindBarButton(icon: "chevron.up", help: "Previous match ⇧⌘G", disabled: find.total == 0) { step(-1) }
            FindBarButton(icon: "chevron.down", help: "Next match ⌘G", disabled: find.total == 0) { step(1) }
            FindBarButton(icon: "xmark", help: "Close Find ⎋", disabled: false, action: find.hide)
        }
        .padding(.leading, theme.spacing.m)
        .padding(.trailing, theme.spacing.xs)
        .padding(.vertical, theme.spacing.xs)
        .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(theme.surface3))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).stroke(theme.borderStrong, lineWidth: 1))
        .shadow(color: .black.opacity(0.2), radius: 8, y: 2)
        .onAppear { text = find.query }
        .onChange(of: text) { _, query in
            Task { await find.search(query) }
        }
    }

    private var count: String {
        guard !find.query.isEmpty else { return "" }
        guard find.total > 0 else { return "No results" }
        return "\(find.current)/\(find.total)\(find.more ? "+" : "")"
    }

    private func step(_ delta: Int) {
        Task { delta < 0 ? await find.previous() : await find.next() }
    }
}

private struct FindBarButton: View {
    let icon: String
    let help: String
    let disabled: Bool
    let action: () -> Void

    @Environment(\.theme) private var theme
    @State private var hovering = false

    var body: some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(theme.uiSmallStrong)
                .foregroundStyle(theme.text2)
                .frame(width: theme.control, height: theme.control)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering && !disabled ? theme.hover : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? 0.5 : 1)
        .onHover { hovering = $0 }
        .help(help)
    }
}

private struct AskAnchor: Equatable {
    let block: String
    let rev: Int

    @MainActor static var moved = RecentCache<String, AskAnchor>(limit: 32)

    init?(_ node: SDUINode) {
        guard let block = node.string("anchor"), !block.isEmpty else { return nil }
        self.block = block
        rev = node.props["anchorRev"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0
    }
}
