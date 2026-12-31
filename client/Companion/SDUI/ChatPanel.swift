import SwiftUI

import ClubmateClient
import CompanionKit

struct ChatPanel: View {
    let connection: ComputerConnection
    let workspace: String
    @Environment(AppNavigation.self) private var navigation
    @Environment(ClientHost.self) private var host
    static let width: CGFloat = 400
    static let rowHeight: CGFloat = 56
    private var screens: WorkspaceScreens? { host.screens(WorkspaceKey(computer: connection.computer.id, workspace: workspace)) }

    private var page: String? {
        navigation.path(.wiki).last { $0.destination.wikiPage != nil }?.destination.wikiPage
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Text("Chat")
                    .font(.headline)
                Spacer()
                Button {
                    withAnimation(.easeInOut(duration: 0.3)) { navigation.toggleChat() }
                } label: {
                    Image(systemName: "xmark")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                        .frame(width: 44, height: 44)
                        .contentShape(.rect)
                }
                .accessibilityLabel("Close Chat")
                .accessibilityIdentifier("chat.close")
            }
            .padding(.leading, 16)
            .padding(.trailing, 4)
            Divider()
            if let screens, let page {
                let start = ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.beside, params: ["owner": WikiPluginInfo.id, "ref": page])
                ScreenPage(screens.place?.current?.besides?[page] ?? start, in: screens, connection: connection)
                    .id(page)
            }
        }
        .background(Color.plainGround)
        .environment(\.sduiRowHeight, Self.rowHeight)
        .onAppear { _ = navigation.takeChatOpen() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("chat.panel")
    }
}

struct ChatDock<Content: View>: View {
    let tab: CompanionTab
    let connection: ComputerConnection
    @ViewBuilder let content: Content
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        HStack(spacing: 0) {
            content
            if tab == .wiki, navigation.chatDocked, !navigation.readingView, let workspace = navigation.workspace(for: connection) {
                Divider()
                ChatPanel(connection: connection, workspace: workspace.id)
                    .id(workspace.id)
                    .frame(width: ChatPanel.width)
                    .transition(.move(edge: .trailing))
            }
        }
    }
}

struct ReadingFeed: View {
    @Environment(AppNavigation.self) private var navigation
    @Environment(ClientHost.self) private var host

    private struct Reading: Equatable {
        let key: WorkspaceKey
        let page: String?
        let place: ObjectIdentifier?
        let isKept: Bool
    }

    private var reading: Reading? {
        guard let key = navigation.workspaceKey else { return nil }
        let page = navigation.path(.wiki).last { $0.destination.wikiPage != nil && ($0.workspace ?? key) == key }?.destination.wikiPage
        let place = host.screens(key)?.place
        return Reading(key: key, page: page, place: place.map(ObjectIdentifier.init), isKept: place?.current != nil)
    }

    var body: some View {
        Color.clear
            .onChange(of: reading, initial: true) { _, now in
                if let now { host.screens(now.key)?.read(now.page) }
            }
    }
}

struct ChatButton: ViewModifier {
    let connection: ComputerConnection
    let workspace: String
    let visible: Bool
    @Environment(AppNavigation.self) private var navigation

    func body(content: Content) -> some View {
        content
            .toolbar {
                if UIDevice.current.userInterfaceIdiom == .pad {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button {
                            withAnimation(.easeInOut(duration: 0.3)) { navigation.toggleChat() }
                        } label: {
                            Image(systemName: "bubble.left.and.text.bubble.right")
                                .symbolVariant(navigation.chatShown ? .fill : .none)
                        }
                        .accessibilityLabel("Chat")
                        .accessibilityIdentifier("wiki.chat")
                    }
                }
            }
            .sheet(isPresented: Binding(get: { visible && navigation.chatShown && !navigation.chatDocked }, set: { if !$0, navigation.chatShown { navigation.toggleChat() } })) {
                ChatPanel(connection: connection, workspace: workspace)
                    .presentationDetents([.medium, .large])
            }
    }
}
