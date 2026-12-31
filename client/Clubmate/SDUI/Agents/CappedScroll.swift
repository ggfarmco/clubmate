import SwiftUI

struct CappedScroll<Content: View>: View {
    var rows = 24
    /// In place of rows, where the height is not a count of list rows.
    var limit: CGFloat?
    @ViewBuilder let content: Content

    @State private var height: CGFloat = 0
    @Environment(\.theme) private var theme

    var body: some View {
        ScrollView {
            content
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        }
        .frame(height: min(height, limit ?? theme.rowHeight * CGFloat(rows)))
        .clipped()
    }
}
