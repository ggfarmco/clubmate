import AppKit
import SwiftUI

import ClubmateKit

struct KeysNodeView: View {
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
            .environment(\.keysFocused, focused)
            .environment(\.keysRefocus, KeysRefocus { focused = true })
            .environment(\.keysPane, pane)
            .environment(\.quietKeys, node.bool("quiet") == true)
            .environment(\.keysHandle, { handle($0) })
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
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

    private var pane: FocusedPane? { node.string("hints").map { .keys($0, entries: node.keyEntries()) } }

    private func handle(_ event: NSEvent) -> Bool {
        guard chatKeys?.held != true else { return false }
        guard let key = combos.first(where: { $0.combo.fires(on: event, overMenu: true) }) else {
            guard CardPathsKeys.folds(event, slot: dispatch.slot), let id = CardPathsKeys.id(in: node) else { return false }
            Motion.disclose { SDUITimeViews.shared.toggle(id, default: true) }
            return true
        }
        if key.name == "esc", let pick = GraphViews.shared.pick(header, dispatch), GraphViews.shared.escape(GraphKey(pick.node, dispatch)) { return true }
        if !event.isARepeat || Self.repeating.contains(key.name) {
            dispatch(node, .submit(.string(key.name)))
        }
        return true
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
    @Entry var keysFocused = false
    @Entry var keysRefocus: KeysRefocus?
    @Entry var keysPane: FocusedPane?
    @Entry var quietKeys = false
    @Entry var formAnchor: String?
    @Entry var keysHandle: (@MainActor (NSEvent) -> Bool)?
}
