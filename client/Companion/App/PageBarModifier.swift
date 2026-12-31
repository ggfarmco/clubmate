import SwiftUI

import CompanionKit

/// The bar shows the title of a document after the title in the text left the page.
@MainActor
@Observable
final class DocumentReading {
    private(set) var titled = false
    @ObservationIgnored private var offset = 0.0
    @ObservationIgnored private var titleEnd = 44.0

    func scroll(to offset: Double) {
        self.offset = offset
        settle()
    }

    /// Where the last line of the title ends, counted from the start of the page.
    func titleEnds(at end: Double) {
        titleEnd = end
        settle()
    }

    private func settle() {
        if (offset >= titleEnd) != titled { titled.toggle() }
    }
}

extension EnvironmentValues {
    @Entry var documentReading: DocumentReading?
    @Entry var readingView = false
}

struct HidePageBar: PreferenceKey {
    static let defaultValue = false
    static func reduce(value: inout Bool, nextValue: () -> Bool) {
        let hidden = nextValue()
        value = value || hidden
    }
}

/// The bar of a page stays while the page scrolls. Only the Reading View of the iPad and a page that asks for it (`HidePageBar`) hide it.
struct PageBarModifier: ViewModifier {
    let reading: DocumentReading
    @State private var hideBar = false
    @Environment(\.readingView) private var readingView

    func body(content: Content) -> some View {
        content
            .environment(\.documentReading, reading)
            .onPreferenceChange(HidePageBar.self) { hideBar = $0 }
            .toolbarVisibility(readingView || hideBar ? .hidden : .automatic, for: .navigationBar)
    }
}
