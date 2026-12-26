import SwiftUI

import ClubmateKit

struct BarNote {
    let text: String
    let action: String
    let dismiss: @MainActor () -> Void
}

enum SDUIClientAction {
    static let hideChat = "hideChat"
    static let toggleChat = "toggleChat"
    static let showChat = "showChat"
    static let hideSplit = "hideSplit"
    static let pairDevice = "pairDevice"
    static let switchBranch = "switchBranch"
    static let newWorktree = "newWorktree"
    static let addFolder = "addFolder"
    static let manageFolders = "manageFolders"
    static let quitNvim = "quitNvim"
    static let closeDecision = "closeDecision"
    static let docOps = ["docReject": "reject", "docSkipRest": "skipRest", "docAside": "asideOpen"]
}

struct ClientAction: Equatable {
    let key: String
    let run: @MainActor (String) -> Bool

    nonisolated static func == (lhs: ClientAction, rhs: ClientAction) -> Bool {
        lhs.key == rhs.key
    }

    @MainActor
    func callAsFunction(_ action: String) -> Bool {
        run(action)
    }
}

struct NeedsPassed: Equatable {
    let store: WorkspaceUIStore

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.store === rhs.store }

    @MainActor
    func callAsFunction(_ passed: Bool) {
        if store.needsPassed != passed { store.needsPassed = passed }
    }
}

extension EnvironmentValues {
    @Entry var barNote: BarNote?
    @Entry var needsPassed: NeedsPassed?
    @Entry var railKeys: [String: String] = [:]
    @Entry var sduiClientAction: ClientAction?
    @Entry var sduiMenuClientAction: (@MainActor @Sendable (_ action: String, _ item: String) -> Bool)?
}

struct BarNoteView: View {
    let note: BarNote

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.l) {
            Text(note.text)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button(note.action) { note.dismiss() }
                .testNode("barNote/dismiss", role: "button", label: note.action)
                .buttonStyle(.plain)
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
                .padding(theme.spacing.badge)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear))
                .onHover { hovering = $0 }
        }
        .padding(.leading, theme.spacing.xl)
        .padding(.trailing, theme.spacing.m)
        .padding(.bottom, theme.spacing.m)
    }

    @State private var hovering = false
}

struct KeyCapLabel: View {
    let label: String
    var onAccent = false

    @Environment(\.theme) private var theme

    var body: some View {
        Text(label)
            .font(theme.uiSmall)
            .foregroundStyle(onAccent ? theme.onAccent : theme.muted)
            .padding(theme.spacing.badge)
            .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(onAccent ? theme.onAccent.opacity(0.6) : theme.borderStrong))
            .fixedSize()
    }
}
