import SwiftUI

import CompanionKit
import ClubmateClient

struct InboxTray: View {
    let context: PluginContext

    var body: some View {
        let news = context.model.inboxHasNews
        Button {
            context.navigation.openInbox()
        } label: {
            Image(systemName: "tray")
                .overlay(alignment: .topTrailing) {
                    if news {
                        Circle()
                            .fill(Color.warning)
                            .frame(width: 9, height: 9)
                            .offset(x: 4, y: -3)
                    }
                }
        }
        .accessibilityLabel("Inbox")
        .accessibilityValue(news ? "Something waits" : "")
        .accessibilityIdentifier("inbox.tray")
    }
}

struct InboxFeeds: View {
    let model: CompanionModel
    @Environment(ClientHost.self) private var host

    var body: some View {
        ForEach(model.computers) { computer in
            if let screens = host.computers[computer.id]?.screens(for: CompanionKit.ScreenRoute.inbox, in: nil) {
                InboxFeed(model: model, screens: screens).id(ObjectIdentifier(screens))
            }
        }
    }
}

private struct InboxFeed: View {
    @Environment(ClientHost.self) private var host
    let model: CompanionModel
    let screens: WorkspaceScreens
    @State private var page: ScreenModel?

    var body: some View {
        Color.clear
            .onAppear {
                if page == nil {
                    page = screens.client.open(ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.inbox))
                }
            }
            .onChange(of: page?.sight, initial: true) { _, _ in apply() }
            .onDisappear {
                if let page { screens.client.close(page.ref) }
                page = nil
            }
    }

    private func apply() {
        let id = screens.ref.computer
        guard let tree = page?.tree, let activity = tree.props["activity"],
              let connection = model.connection(id), host.computers[id]?.screens(for: CompanionKit.ScreenRoute.inbox, in: nil) === screens else { return }
        connection.inboxActivity(activity, live: page?.status == .live)
        var next = model.inbox
        next.replaceNotices(tree.props["notices"]?.arrayValue ?? [], computer: id, defaults: .standard)
        if next != model.inbox { model.inbox = next }
    }
}
