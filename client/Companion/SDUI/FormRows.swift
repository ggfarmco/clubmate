import SwiftUI

import CompanionKit

/// Rows with rules between them. A text about the row over it has no rule.
struct FormRows: View {
    let rows: [SDUIChild]
    let context: SDUIContext
    var padding: CGFloat = 16

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                if index > 0, row.node.children.first?.type != "icon" { Divider().padding(.leading, padding) }
                SDUINodeView(node: row.node, context: context)
                    .padding(.horizontal, padding)
                    .padding(.vertical, 6)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    .modifier(NameAway(row: row.id))
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .environment(\.sduiInset, 0)
        .environment(\.sduiFormRow, true)
    }
}

/// One card of rows.
struct RowsCard: View {
    let rows: [SDUIChild]
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset

    var body: some View {
        FormRows(rows: rows, context: context)
            .background(Color.surface1, in: .rect(cornerRadius: 22))
            .padding(.horizontal, inset)
    }
}

/// A row that opens its body. The form keeps which rows are open, so a change of another field leaves them so.
struct FoldRow: View {
    let id: String
    let fold: SDUINode.Fold
    let context: SDUIContext
    @Environment(\.sduiForm) private var form
    @Environment(\.dynamicTypeSize) private var typeSize

    private var isOpen: Bool { form?.openRows.contains(id) == true }
    private var isLarge: Bool { typeSize >= .xxLarge }
    private var marks: [String] {
        fold.row.children.dropFirst().compactMap { $0.string("text") } + (fold.isEmpty ? [fold.words] : [])
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button(action: toggle) { head }
                .buttonStyle(.plain)
                .accessibilityValue(isOpen ? "Expanded" : fold.words)
                .accessibilityIdentifier(id)
            if isOpen {
                FormRows(rows: fold.body.identifiedChildren, context: context, padding: 0)
                    .onDisappear { form?.forget(UIForm.fieldIDs(in: fold.body)) }
            }
        }
    }

    private var head: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            VStack(alignment: .leading, spacing: 4) {
                Text(fold.row.children.first?.string("text") ?? "").multilineTextAlignment(.leading)
                if isLarge { ForEach(marks, id: \.self, content: note) }
                if !fold.isEmpty, !isOpen { note(fold.words) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if !isLarge { ForEach(marks, id: \.self) { note($0).fixedSize() } }
            Image(systemName: "chevron.right")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Color.captionInk)
                .rotationEffect(.degrees(isOpen ? 90 : 0))
                .accessibilityHidden(true)
        }
        .frame(minHeight: 32)
        .contentShape(.rect)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.footnote).foregroundStyle(Color.captionInk).multilineTextAlignment(.leading)
    }

    private func toggle() {
        Motion.disclose {
            if isOpen { form?.openRows.remove(id) } else { form?.openRows.insert(id) }
        }
    }
}

/// A label with its marks, and under it a select that shows all its options.
struct InlineChoiceRow: View {
    let label: SDUINode
    let select: SDUINode
    let notes: [SDUINode]
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                SDUINodeView(node: label, context: context)
                Spacer(minLength: 0)
                ForEach(Array(notes.filter { $0.string("style") != "caption" }.enumerated()), id: \.offset) { SDUINodeView(node: $1, context: context) }
            }
            SDUINodeView(node: select, context: context)
            ForEach(Array(notes.filter { $0.string("style") == "caption" }.enumerated()), id: \.offset) { SDUINodeView(node: $1, context: context) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .environment(\.sduiInset, 0)
        .padding(.horizontal, inset)
    }
}

/// Tells the form that the row with the name scrolled away, so that the bar names it.
struct NameAway: ViewModifier {
    let row: String
    @Environment(\.nameRow) private var name

    func body(content: Content) -> some View {
        content.onGeometryChange(for: Bool.self) { $0.frame(in: .scrollView).maxY <= 0 } action: { away in
            if let name, name.id == row { name.away(away) }
        }
    }
}

struct NameRow {
    let id: String
    let away: @MainActor (Bool) -> Void
}

extension EnvironmentValues {
    @Entry var nameRow: NameRow?
}
