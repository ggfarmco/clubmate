import SwiftUI

import ClubmateDocument
import ClubmateShared
import CompanionKit

struct SDUIPage {
    let title: String
    var find: DocumentFind?

    func dropTitle(_ html: String) -> String {
        guard let match = html.firstMatch(of: /^\s*<h1[^>]*>(.*?)<\/h1>/.dotMatchesNewlines()) else { return html }
        let text = String(match.1).replacing(/<[^>]+>/, with: "").trimmingCharacters(in: .whitespacesAndNewlines)
        return text == title ? String(html[match.range.upperBound...]) : html
    }
}

extension EnvironmentValues {
    @Entry var sduiPage: SDUIPage?
    @Entry var pageNote: AnyView?
    @Entry var textTitle: String?
}

extension SDUINode {
    var isPageHeader: Bool {
        type == "header" && string("field") == nil
    }

    var pageDocument: (header: SDUINode, document: SDUINode)? {
        guard type == "stack", string("direction") != "horizontal", children.count == 2, children[0].isPageHeader, children[1].type == "document", children[1].string("size") != "fit" else { return nil }
        return (children[0], children[1])
    }
}

struct PageHeaderInline: View {
    let node: SDUINode
    let page: SDUIPage
    let sectionLine: String?
    var inset: CGFloat = 20
    var titled = true

    private var title: String? {
        let title = node.string("title") ?? ""
        return !titled || title.isEmpty || title == page.title ? nil : title
    }

    private var meta: String? {
        guard sectionLine != nil, let meta = node.string("meta"), !meta.isEmpty else { return nil }
        return meta
    }

    var isEmpty: Bool {
        title == nil && meta == nil && node.headerBadges().isEmpty
    }

    var body: some View {
        if !isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                if let title {
                    Text(title)
                        .font(.title2.weight(.bold))
                        .lineLimit(2)
                }
                if let meta {
                    UnitLine(text: meta)
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                }
                let badges = node.headerBadges()
                if !badges.isEmpty {
                    FlowLayout(spacing: 6) {
                        ForEach(Array(badges.enumerated()), id: \.offset) { _, badge in
                            BadgeView(text: badge.text, tone: badge.tone)
                        }
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, inset)
            .padding(.bottom, 8)
        }
    }
}

/// The title of a page at the start of its text. It has the whole title, and scrolls away with the text.
struct PageHeaderColumn: View {
    let title: String
    var meta: String?
    var badges: [SDUIHeaderBadge] = []
    var aside = false
    let pad: Bool
    /// A value, not the environment: the web view holds this header in a host of its own.
    let reading: DocumentReading?

    static let space = "pageHeader"

    var body: some View {
        Group {
            if pad {
                PadProse(aside: aside) { lines.frame(maxWidth: .infinity, alignment: .leading) }
            } else {
                lines
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 24) // the side padding of a document in document.css
            }
        }
        .padding(.top, 10)
        .padding(.bottom, 14)
    }

    private var lines: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.title.weight(.bold))
                .fixedSize(horizontal: false, vertical: true)
                .onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(Self.space)).maxY } action: { reading?.titleEnds(at: $0) }
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("page.title")
            if let meta, !meta.isEmpty {
                UnitLine(text: meta)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            if !badges.isEmpty {
                FlowLayout(spacing: 6) {
                    ForEach(Array(badges.enumerated()), id: \.offset) { _, badge in
                        BadgeView(text: badge.text, tone: badge.tone)
                    }
                }
                .padding(.top, 6)
            }
        }
    }

    static func meta(_ parts: String?...) -> String? {
        let line = parts.compactMap { $0?.isEmpty == false ? $0 : nil }.joined(separator: " · ")
        return line.isEmpty ? nil : line
    }
}

/// The name of the page in a tree from a plugin: the bar shows it after it left the page.
struct TitleInText: ViewModifier {
    let title: String?
    @Environment(\.textTitle) private var textTitle
    @Environment(\.documentReading) private var reading
    @Environment(\.sduiInScroll) private var inScroll

    func body(content: Content) -> some View {
        if let title, title == textTitle {
            content.onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(PageHeaderColumn.space)).maxY } action: { end in
                reading?.titleEnds(at: inScroll ? end : .infinity)
            }
        } else {
            content
        }
    }
}

/// The page tells how far it is scrolled.
struct ReadingScroll: ViewModifier {
    @Environment(\.documentReading) private var reading
    @Environment(\.textTitle) private var textTitle

    func body(content: Content) -> some View {
        content.onScrollGeometryChange(for: Double.self) { $0.contentOffset.y + $0.contentInsets.top } action: { _, now in
            if textTitle != nil { reading?.scroll(to: now) }
        }
    }
}

/// The title of a page in the bar. A page with its title in the text shows it there only after that title left the page; the place in the bar is kept, so the height of the bar does not change.
struct PageTitleBar: ViewModifier {
    enum Place {
        case bar(NavigationBarItem.TitleDisplayMode, subtitle: String? = nil)
        case text
        /// A page that has no text yet.
        case missing
    }

    let title: String
    let caption: String?
    let place: Place
    @Environment(\.documentReading) private var reading
    @Environment(\.horizontalSizeClass) private var sizeClass

    func body(content: Content) -> some View {
        switch place {
        case .bar(let mode, let subtitle?): content.navigationBarTitleDisplayMode(mode).navigationSubtitle(subtitle)
        case .bar(let mode, nil): content.navigationBarTitleDisplayMode(mode)
        // One branch: with two, the page and its bar item are built again when the text arrives.
        case .text, .missing: reserved(content, shown: isMissing || reading?.titled ?? true)
        }
    }

    private var isMissing: Bool {
        if case .missing = place { true } else { false }
    }

    private func reserved(_ content: Content, shown: Bool) -> some View {
        content
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    VStack(spacing: 0) {
                        Text(title)
                            .font(.headline)
                            .accessibilityIdentifier("page.barTitle")
                        if !PadLayout.on(sizeClass), let caption {
                            Text(caption)
                                .font(.caption)
                                .foregroundStyle(Color.captionInk)
                        }
                    }
                    .lineLimit(1)
                    .modifier(BarTitleRoom())
                    .opacity(shown ? 1 : 0)
                    .animation(.easeOut(duration: 0.2), value: shown)
                    .accessibilityHidden(!shown)
                }
            }
    }
}

struct PageHeaderBar: ViewModifier {
    let node: SDUINode
    let context: SDUIContext
    let find: DocumentFind?
    var document: SDUINode?
    @State private var confirming: SDUINode?
    @Environment(\.sduiForm) private var form
    @Environment(\.sectionLine) private var sectionLine
    @Environment(\.backChipShown) private var chip

    private var bar: [SDUIChild] {
        guard sectionLine == nil, !chip else { return [] }
        return Array(node.headerBar.filter { $0.node.string("variant") == "primary" }.prefix(2))
    }

    private var more: [SDUIChild] {
        let ids = Set(bar.map(\.id))
        return node.headerButtons.filter { !ids.contains($0.id) }
    }

    func body(content: Content) -> some View {
        content
            .preference(key: PageVoiceKey.self, value: true)
            .toolbar {
                ToolbarItemGroup(placement: .topBarTrailing) {
                    ForEach(bar) { child in
                        Button(child.node.string("label") ?? "") { press(child.node) }
                            .disabled(child.node.bool("disabled") == true)
                    }
                }
                PageVoiceItem()
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        if let document, document.askPerson != nil { AskPersonButton(node: document, context: context) }
                        ShowInButton()
                        if let find {
                            Button("Find in Page", systemImage: "magnifyingglass") { find.show() }
                        }
                        HeaderMenuItems(buttons: more, press: press)
                    } label: {
                        Image(systemName: "ellipsis")
                    }
                    .accessibilityLabel("More Actions")
                }
            }
            .modifier(HeaderConfirm(button: $confirming, context: context, form: form))
    }

    private func press(_ button: SDUINode) {
        if button.confirmation() != nil { confirming = button } else { SDUIPress.run(button, context: context, form: form) }
    }
}
