import SwiftUI

struct PickerRows<Item: Identifiable, Row: View>: View {
    let items: [Item]
    let selection: Int
    let height: CGFloat
    @ViewBuilder let row: (Int, Item) -> Row

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(Array(items.enumerated()), id: \.element.id) { index, item in
                        row(index, item)
                    }
                }
            }
            .frame(height: height)
            .onChange(of: selection) { _, selection in
                if items.indices.contains(selection) { proxy.scrollTo(items[selection].id) }
            }
        }
    }
}

struct PickerLine: View {
    let text: String
    let font: Font
    let height: CGFloat

    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .font(font)
            .foregroundStyle(theme.muted)
            .wholeText()
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, theme.gutter * 1.5)
            .frame(minHeight: height)
    }
}

private struct PickerRowChrome: ViewModifier {
    let selected: Bool

    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content
            .font(theme.ui)
            .lineLimit(1)
            .padding(.horizontal, theme.gutter * 1.5)
            .frame(height: theme.rowHeight + 2)
            .rowHighlight(selected ? theme.selected : .clear, bar: selected ? theme.accent : nil, text: theme.gutter * 1.5)
            .contentShape(Rectangle())
    }
}

extension View {
    func pickerRow(selected: Bool) -> some View {
        modifier(PickerRowChrome(selected: selected))
    }
}
