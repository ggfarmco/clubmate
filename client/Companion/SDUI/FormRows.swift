import SwiftUI

import CompanionKit

/// How the keys of the text fields of one card stand: all at one width beside their fields, or all above them.
struct FieldKeys: Equatable {
    let width: CGFloat
    let stacked: Bool
}

extension SDUINode {
    /// The key of a row that is a key and its control.
    var propertyKey: SDUINode? {
        guard type == "stack", string("direction") == "horizontal", children.count > 1, let first = children.first, first.type == "text", first.string("style") == "muted" else { return nil }
        return first
    }
}

/// Rows with rules between them. A text about the row over it has no rule.
struct FormRows: View {
    let rows: [SDUIChild]
    let context: SDUIContext
    var padding: CGFloat = 16
    @Environment(\.fieldKeys) private var outer
    @Environment(\.dynamicTypeSize) private var textSize
    @ScaledMetric private var fieldLabel: CGFloat = 80
    @State private var room = 0.0
    @State private var keyWidth = 0.0
    @State private var hintWidth = 0.0

    /// The keys and hints of the text fields of the card, also those in the rows that fold.
    private static func fields(_ rows: [SDUIChild]) -> [(key: String, hint: String)] {
        rows.flatMap { row -> [(key: String, hint: String)] in
            if let fold = row.node.fold { return fields(fold.body.identifiedChildren) }
            guard let key = row.node.propertyKey, let field = row.node.children.last, field.type == "textField" else { return [] }
            return [(key.string("text") ?? "", field.string("placeholder") ?? "")]
        }
    }

    private func keys(_ fields: [(key: String, hint: String)]) -> FieldKeys? {
        guard !fields.isEmpty else { return nil }
        let width = max(fieldLabel, keyWidth)
        return FieldKeys(width: width, stacked: textSize.isAccessibilitySize || room > 0 && width + 12 + hintWidth > room)
    }

    private func widest(_ words: [String], _ width: Binding<Double>) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(words.enumerated()), id: \.offset) { Text($0.element) }
        }
        .fixedSize()
        .onGeometryChange(for: Double.self) { $0.size.width } action: { width.wrappedValue = $0 }
    }

    var body: some View {
        // A card in a card keeps the decision of the outer one.
        let fields = outer == nil ? Self.fields(rows) : []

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
        .environment(\.fieldKeys, outer ?? keys(fields))
        .onGeometryChange(for: Double.self) { $0.size.width } action: { room = $0 - 2 * padding }
        .background(alignment: .topLeading) {
            if !fields.isEmpty {
                // The hint is measured also when the field has a value, so typing does not move the card.
                ZStack(alignment: .topLeading) {
                    widest(fields.map(\.key), $keyWidth)
                    widest(fields.map(\.hint), $hintWidth)
                }
                .hidden()
            }
        }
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
    @Entry var fieldKeys: FieldKeys?
}
