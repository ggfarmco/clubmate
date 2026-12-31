import SwiftUI

import ClubmateKit

/// A row that opens its body. The form keeps which rows are open, so a change of another field leaves them so.
struct FoldRow: View {
    let id: String
    let fold: SDUINode.Fold

    @State private var hovering = false
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.theme) private var theme

    private var isOpen: Bool { form?.openRows.contains(id) == true }
    private var title: String { fold.row.children.first?.string("text") ?? "" }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            Button(action: toggle) { head }
                .buttonStyle(.plain)
                .focusable(false)
                .modifier(FormStop(press: toggle))
                .onHover { hovering = $0 }
                .accessibilityLabel(title)
                .accessibilityValue(fold.words)
                .testNode("fold.\(id)", role: isOpen ? "open" : "closed", label: "\(title) · \(fold.words)")
            if isOpen {
                SDUINodeView(node: fold.body)
                    .equatable()
                    .padding(.leading, theme.uiSize + theme.spacing.m)
                    .onDisappear { form?.forget(UIForm.fieldIDs(in: fold.body)) }
            }
        }
        .padding(.vertical, theme.spacing.m)
    }

    private var head: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            DisclosureChevron(expanded: isOpen)
                .foregroundStyle(theme.muted)
                .frame(width: theme.uiSize)
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xl) {
                    Text(title)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 0)
                    ForEach(Array(fold.row.children.dropFirst().enumerated()), id: \.offset) { _, mark in
                        note(mark.string("text") ?? "")
                    }
                    if fold.isEmpty { note(fold.words) }
                }
                if !fold.isEmpty, !isOpen { note(fold.words) }
            }
        }
        .contentShape(Rectangle())
        .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear).padding(-theme.spacing.s))
    }

    private func note(_ text: String) -> some View {
        Text(text).font(theme.uiSmall).foregroundStyle(theme.muted).fixedSize(horizontal: text.count < 20, vertical: true)
    }

    private func toggle() {
        Motion.disclose {
            if isOpen { form?.openRows.remove(id) } else { form?.openRows.insert(id) }
        }
    }
}
