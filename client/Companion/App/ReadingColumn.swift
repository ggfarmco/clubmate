import SwiftUI
import UIKit

import ClubmateShared

extension EnvironmentValues {
    @Entry var proseColumn: CGFloat?
}

extension PadLayout {
    @MainActor private static var columns: [DynamicTypeSize: CGFloat] = [:]

    @MainActor static func column(_ sizeClass: UserInterfaceSizeClass?, _ typeSize: DynamicTypeSize) -> CGFloat? {
        guard on(sizeClass) else { return nil }
        if let column = columns[typeSize] { return column }
        let traits = UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(typeSize))
        let column = ReadingColumn.width(UIFont.preferredFont(forTextStyle: .body, compatibleWith: traits) as CTFont)
        columns[typeSize] = column
        return column
    }
}

private struct ProseColumnReader: ViewModifier {
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dynamicTypeSize) private var typeSize

    func body(content: Content) -> some View {
        content.environment(\.proseColumn, PadLayout.column(sizeClass, typeSize))
    }
}

private struct ProseColumn: ViewModifier {
    @Environment(\.proseColumn) private var column

    func body(content: Content) -> some View {
        content.frame(maxWidth: column, alignment: .leading)
    }
}

private struct ReadingColumnFrame: ViewModifier {
    let alignment: Alignment
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dynamicTypeSize) private var typeSize

    func body(content: Content) -> some View {
        content.frame(maxWidth: PadLayout.column(sizeClass, typeSize), alignment: alignment)
    }
}

extension View {
    func readsInColumn() -> some View {
        modifier(ProseColumnReader())
    }

    func proseColumn() -> some View {
        modifier(ProseColumn())
    }

    func readingColumn(_ alignment: Alignment) -> some View {
        modifier(ReadingColumnFrame(alignment: alignment))
    }
}
