import SwiftUI

import ClubmateClient
import ClubmateKit

/// Another live screen in the place of its node. A screen that is shown so shows none itself.
struct ScreenNodeView: View {
    static let type = "screen"
    static let prefix = "embed:"

    let node: SDUINode

    @Environment(AppModel.self) private var app
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.screenEmbedded) private var embedded

    /// The slot of a page has its address in it, so two pages never share the seat.
    static func slot(_ node: SDUINode, in page: String) -> String {
        prefix + page.replacing(RoutedSlots.view, with: ":") + "/" + (node.id ?? "")
    }

    var body: some View {
        if embedded {
            if let fallback = node.props["fallback"].flatMap(SDUINode.init) { SDUINodeView(node: fallback).equatable() }
        } else if let screens = app.client.screens(dispatch.workspaceID), let ref = node.screenRef(in: screens.ref), !SectionRoute.columns.contains(ref.route) {
            let slot = Self.slot(node, in: dispatch.slot)
            ScreenPane(screens: screens, slot: slot) { EmptyNodeView(text: "") }
                .environment(\.screenEmbedded, true)
                .onChange(of: ref, initial: true) { screens.embed(ref, at: slot) }
                .onDisappear { screens.close(slot, holding: ref) }
        }
    }
}

extension EnvironmentValues {
    @Entry var screenEmbedded = false
}
