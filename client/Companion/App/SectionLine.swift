import SwiftUI

import CompanionKit

struct ShowIn {
    let tab: CompanionTab
    let destination: Destination
}

extension EnvironmentValues {
    @Entry var showIn: ShowIn?
    @Entry var sectionLine: String?
}

struct ShowInButton: View {
    @Environment(\.showIn) private var showIn
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        if let showIn {
            Button("Show in \(showIn.tab.title)", systemImage: showIn.tab.systemImage) {
                navigation.show(in: showIn.tab, showIn.destination)
            }
        }
    }
}

/// A page whose bar draws the section line itself. Without this the system adds the line under that title and moves it.
struct SectionLineKey: PreferenceKey {
    static let defaultValue = false

    static func reduce(value: inout Bool, nextValue: () -> Bool) {
        value = value || nextValue()
    }
}

struct SectionLineModifier: ViewModifier {
    let entry: StackEntry
    let tab: CompanionTab
    @Environment(AppNavigation.self) private var navigation
    @Environment(CompanionModel.self) private var model
    @State private var drawn = false

    func body(content: Content) -> some View {
        if !entry.destination.lives(in: tab), let line = entry.destination.sectionLine(workspace: navigation.workspaceName(entry.workspace)) {
            subtitled(content, line)
                .environment(\.showIn, showIn)
                .environment(\.sectionLine, line)
        } else {
            content
        }
    }

    @ViewBuilder
    private func subtitled(_ content: Content, _ line: String) -> some View {
        if entry.destination.reads {
            content
        } else {
            content
                .onPreferenceChange(SectionLineKey.self) { drawn = $0 }
                .navigationSubtitle(drawn ? "" : line)
        }
    }

    private var showIn: ShowIn? {
        guard let target = entry.destination.tab, entry.workspace == nil,
              navigation.shows(target, model) else { return nil }
        return ShowIn(tab: target, destination: entry.destination)
    }
}
