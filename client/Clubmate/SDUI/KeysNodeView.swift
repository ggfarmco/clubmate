import AppKit
import SwiftUI

import ClubmateKit

@Observable @MainActor
final class OpenCursor {
    var field: String?
    var option = 0
    var armed = false
    var stroke = 0
    var key = ""

    func move(_ id: String?) {
        field = id
        option = 0
        armed = false
    }
}

struct KeysNodeView: View {
    @State private var cursor = OpenCursor()
    let node: SDUINode

    @FocusState private var focused: Bool
    @Environment(\.isFocused) private var paneFocused
    @Environment(\.paneFocusOwner) private var focusOwner
    @Environment(\.focusRouter) private var router
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.sduiPageHeader) private var header
    @Environment(\.chatKeys) private var chatKeys

    private static let repeating: Set<String> = ["up", "down", "j", "k"]

    private var combos: [(name: String, combo: KeyCombo)] {
        (node.props["keys"]?.arrayValue ?? []).compactMap { value in
            value.stringValue.map { name in ShortcutOverrides.shared.combos(name, slot: dispatch.slot).map { (name, $0) } }
        }.flatMap(\.self)
    }

    var body: some View {
        SDUIChildren(node: node)
            .environment(\.openCursor, node.string("action") == "openKey" ? cursor : nil)
            .background {
                if TestMode.current, let id = node.id, node.string("action") == "openKey" {
                    Color.clear.testNode(id + "/cursor", role: cursor.armed ? "armed" : "cursor", label: cursor.field)
                }
            }
            .environment(\.keysFocused, focused)
            .environment(\.keysRefocus, KeysRefocus { focused = true })
            .environment(\.keysPane, pane)
            .environment(\.quietKeys, node.bool("quiet") == true)
            .environment(\.keysHandle, { handle($0) })
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .onChange(of: cursor.field) { _, field in
                guard node.id == "openQueue", let field,
                      let row = OpenAnswers(node).rows.first(where: { $0.field == field }) else { return }
                dispatch(node, .named("highlightSession", .string(row.session)))
            }
            .onChange(of: focused) { _, now in if !now { cursor.armed = false } }
            .background(Color.clear.contentShape(Rectangle()).onTapGesture { focused = true })
            .keyMonitor(active: focused, handle: handle)
            .reportsFocus(GraphViews.shared.pane(header, dispatch) ?? pane ?? .openItems, focused)
            .onChange(of: PaneClaim(focused: paneFocused, page: node.id), initial: true) { _, claim in
                if claim.focused, node.bool("pane") == true, focusOwner == nil || focusOwner == node.id { focused = true }
            }
            .onFocusPending(router, initial: true) {
                if let id = node.id, router?.pending?.node != nil, router?.take(dispatch.slot, node: id) == true { focused = true }
            }
    }

    private var pane: FocusedPane? {
        if cursor.armed { return .keys("1–4 ask aside about · ⎋ cancel", entries: node.keyEntries()) }
        return node.string("hints").map { .keys($0, entries: node.keyEntries()) }
    }

    private func handle(_ event: NSEvent) -> Bool {
        guard chatKeys?.held != true else { return false }
        if cursor.armed, event.keyCode == 53 {
            cursor.armed = false
            return true
        }
        guard let key = combos.first(where: { $0.combo.fires(on: event, overMenu: true) }) else {
            guard CardPathsKeys.folds(event, slot: dispatch.slot), let id = CardPathsKeys.id(in: node) else { return false }
            Motion.disclose { SDUITimeViews.shared.toggle(id, default: true) }
            return true
        }
        if key.name == "esc", let pick = GraphViews.shared.pick(header, dispatch), GraphViews.shared.escape(GraphKey(pick.node, dispatch)) { return true }
        if !event.isARepeat || Self.repeating.contains(key.name) {
            if let router, let field = foldedField(in: node, key: key.name) {
                router.request(dispatch.slot, node: field)
            } else if node.string("action") == "openKey" { openKey(key.name) }
            else { dispatch(node, .submit(.string(key.name))) }
        }
        return true
    }
    // A mention starts in the same editor as a thread post.
    private func foldedField(in item: SDUINode, key: String) -> String? {
        if item.type == "form", let shortcut = FormFold(item.props["folded"])?.key,
           shortcut == key || (shortcut == "t" && key == "shift+2") {
            return UIForm.fieldIDs(in: item).sorted().first
        }
        for child in item.children where child.type != "keys" {
            if let field = foldedField(in: child, key: key) { return field }
        }
        return nil
    }

    private func openKey(_ key: String) {
        let answers = OpenAnswers(node)
        let rows = answers.rows
        guard !rows.isEmpty else { return }
        let index = rows.firstIndex { $0.field == cursor.field } ?? 0
        let row = rows[index]
        if cursor.field != row.field { cursor.move(row.field) }
        switch key {
        case "cmd+return":
            let id = node.id == "openQueue" ? "openQueue/send" : row.session + "/open/send"
            if let send = node.node(type: "button", id: id) {
                dispatch(send, node.id == "openQueue" ? .click : .named("openSend", answers.fields(for: row.session)))
            }
        case "up", "k", "down", "j":
            let direction = ["up", "k"].contains(key) ? -1 : 1
            if row.field.hasSuffix("/next"), row.items.indices.contains(cursor.option + direction) {
                cursor.option += direction
            } else {
                cursor.move(rows[(index + direction + rows.count) % rows.count].field)
            }
        case "return": dispatch(node, .named("openSession", .string(row.session)))
        case "a": cursor.armed.toggle()
        case "1", "2", "3", "4", "o", "x":
            if cursor.armed { sendTarget(answers, row, key) }
            else { cursor.key = key; cursor.stroke += 1 }
        default: sendTarget(answers, row, key)
        }
    }

    private func sendTarget(_ answers: OpenAnswers, _ row: OpenAnswers.Row, _ key: String) {
        cursor.armed = false
        let value = answers.target(row, key: key, option: cursor.option)
        dispatch(node, .named("openKey", value))
    }

}

private struct PaneClaim: Equatable {
    let focused: Bool
    let page: String?
}

enum KeysScope {
    static func owns(_ combo: KeyCombo?, inside: Bool, focused: Bool) -> Bool {
        !inside || combo?.bare != true || focused
    }
}

struct KeysRefocus {
    let take: @MainActor () -> Void
}

extension EnvironmentValues {
    @Entry var openCursor: OpenCursor?
    @Entry var keysFocused = false
    @Entry var keysRefocus: KeysRefocus?
    @Entry var keysPane: FocusedPane?
    @Entry var quietKeys = false
    @Entry var formAnchor: String?
    @Entry var keysHandle: (@MainActor (NSEvent) -> Bool)?
}
