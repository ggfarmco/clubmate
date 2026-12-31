import SwiftUI

/// A scroll bar that stays in sight while the view hides a part of its content.
public struct ScrollMark: ViewModifier {
    private struct Extent: Equatable {
        var offset: CGFloat = 0
        var content: CGFloat = 0
        var view: CGFloat = 0
    }

    private static let width: CGFloat = 4
    private static let least: CGFloat = 28

    private let color: Color?
    @State private var extent = Extent()

    /// Without a color the view keeps the bar of the system.
    public init(_ color: Color?) {
        self.color = color
    }

    @ViewBuilder public func body(content: Content) -> some View {
        if let color { marked(content, color) } else { content }
    }

    private func marked(_ content: Content, _ color: Color) -> some View {
        content
            .scrollIndicators(.never)
            .onScrollGeometryChange(for: Extent.self) { scroll in
                Extent(offset: scroll.contentOffset.y + scroll.contentInsets.top, content: scroll.contentSize.height, view: scroll.visibleRect.height - scroll.contentInsets.top - scroll.contentInsets.bottom)
            } action: { extent = $1 }
            .overlay(alignment: .topTrailing) { mark(color) }
    }

    @ViewBuilder private func mark(_ color: Color) -> some View {
        let hidden = extent.content - extent.view
        if hidden > 1, extent.view > Self.least {
            let length = max(Self.least, extent.view * extent.view / extent.content)
            Capsule()
                .fill(color)
                .frame(width: Self.width, height: length)
                .offset(y: (extent.view - length) * min(max(extent.offset / hidden, 0), 1))
                .padding(.trailing, Self.width / 2)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
    }
}
