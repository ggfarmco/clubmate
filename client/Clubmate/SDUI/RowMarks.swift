import SwiftUI

import ClubmateKit
import ClubmateProtocol

struct RowMarks: View {
    let row: String
    let marks: [SDUIRowMark]
    let reveal: Bool
    let tap: (SDUIRowMark) -> Void

    @Environment(\.theme) private var theme
    @Environment(\.sidebarTerminals) private var terminals

    var body: some View {
        ForEach(marks.filter { $0.state != .start || reveal }) { mark in
            Group {
                if mark.id == RowSplit.terminalsMark, let terminals, let root = RowSplit.worktree(row) {
                    chip(mark)
                        .popover(isPresented: listShown(terminals.store, root), arrowEdge: .trailing) {
                            TerminalList(terminals: terminals, root: root)
                                .environment(\.theme, theme)
                        }
                } else {
                    chip(mark)
                }
            }
            .fixedSize()
            .layoutValue(key: RowPartKey.self, value: .mark(resting: mark.state != .start))
        }
    }

    private func listShown(_ store: WorkspaceUIStore, _ root: String) -> Binding<Bool> {
        Binding(get: { store.terminalList == root }, set: { shown in
            if !shown, store.terminalList == root { store.terminalList = nil }
        })
    }

    private func chip(_ mark: SDUIRowMark) -> some View {
        Button { tap(mark) } label: {
            HStack(spacing: 2) {
                Image(systemName: SymbolName.resolve(mark.icon))
                    .font(.system(size: 9, weight: .semibold))
                if let text = mark.text {
                    Text(text)
                        .font(theme.uiSmall)
                        .monospacedDigit()
                }
            }
            .foregroundStyle(ink(mark.state))
            .padding(.horizontal, 3)
            .frame(height: 16)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(fill(mark.state)))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(mark.label)
        .accessibilityLabel(mark.label)
        .testNode("\(row)/mark/\(mark.id)", role: "button", label: mark.label)
    }

    private func ink(_ state: SDUIRowMark.State) -> Color {
        switch state {
        case .quiet: theme.muted
        case .start: theme.faint
        case .full, .front, .keys: theme.foreground
        }
    }

    private func fill(_ state: SDUIRowMark.State) -> Color {
        switch state {
        case .front: theme.selectedIdle
        case .keys: theme.selected
        case .quiet, .full, .start: .clear
        }
    }
}
