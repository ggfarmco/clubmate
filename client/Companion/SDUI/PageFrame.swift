import SwiftUI

import ClubmateShared
import CompanionKit

struct PageParts {
    let header: SDUINode
    let tabs: SDUINode?
    let content: [SDUIChild]
    let post: SDUINode?

    init?(_ node: SDUINode) {
        guard node.type == "stack", node.string("direction") != "horizontal", let first = node.children.first, first.isPageHeader else { return nil }
        var rest = Array(node.identifiedChildren.dropFirst())
        header = first
        if let own = first.headerTabs {
            tabs = own.node
        } else if let next = rest.first?.node, next.type == "tabs", next.bool("segmented") == true {
            tabs = next
            rest.removeFirst()
        } else {
            tabs = nil
        }
        post = rest.last.flatMap { Self.post($0.node) }
        if post != nil { rest.removeLast() }
        content = rest
    }

    var number: String? { header.string("number").flatMap { $0.isEmpty ? nil : $0 } }

    var title: String {
        let title = header.string("title") ?? ""
        guard let number, title.hasPrefix(number + " ") else { return title }
        return String(title.dropFirst(number.count + 1))
    }

    /// The title stands in the body, after something that comes first.
    var titleBelow: Bool { header.bool("titleBelow") == true }

    /// The name of a page that belongs to a card, such as Details. The title of the card itself starts with its number.
    var pageName: String? {
        guard let number, let title = header.string("title"), !title.hasPrefix(number + " ") else { return nil }
        return title
    }

    func isCard(_ context: SDUIContext) -> Bool { number != nil && context.layout == .card }

    /// A page that asks for one decision: its header is the header of the decision.
    var decision: SDUINode? {
        guard content.count == 1, let node = content.first?.node, node.type == "decision", node.bool("page") == true else { return nil }
        return node
    }

    var ask: SDUINode? { content.lazy.compactMap { Self.ask(in: $0.node) }.first }

    private static func ask(in node: SDUINode) -> SDUINode? {
        return node.type == "ask" ? node : node.children.lazy.compactMap(ask).first
    }

    private static func post(_ node: SDUINode) -> SDUINode? {
        if node.type == "form", node.props["folded"]?.objectValue != nil { return node }
        guard node.type == "stack" else { return nil }
        let rows = node.children.filter { $0.type != "divider" }
        return rows.count == 1 ? post(rows[0]) : nil
    }
}

@MainActor
@Observable
final class PageScroll {
    private(set) var titled = false
    @ObservationIgnored var titleEnd = Double.infinity
    /// The state line of the header is wider than the bar, so it stands under the bar.
    var stateBelow = false

    func moved(_ offset: Double, past end: Double? = nil) {
        let now = offset > end ?? titleEnd
        if titled != now { titled = now }
    }
}

extension EnvironmentValues {
    @Entry var sduiQuiet = false
    @Entry var pageScroll: PageScroll?
    @Entry var pageParts: PageParts?
    @Entry var askForm: SDUIFormState?
}

struct PageFrame: View {
    let parts: PageParts
    let context: SDUIContext

    @State private var scroll = PageScroll()
    @State private var asked = SDUIFormState()
    @State private var width = 0.0
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.stackEntry) private var entry
    @Environment(\.sduiInset) private var inset
    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    private var pad: Bool { PadLayout.on(sizeClass) }
    /// The question of a card keeps its buttons in its own block. Any other question has them at the foot of the page.
    private var ask: SDUINode? { parts.isCard(context) ? nil : parts.ask }
    private var tabsBelow: SDUINode? { pad && PageFrameBar.fitsTabs(width, typeSize, badges: parts.header.headerBadges()) ? nil : parts.tabs }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if drawsItself, let tabs = tabsBelow {
                PageTabs(node: tabs, context: context)
            }
            content
        }
        .scrollEdgeEffectStyle(.soft, for: .top)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if ask == nil, let post = parts.post { FloatingPost(form: post, context: context) }
        }
        .glassFoot { foot }
        .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
        .modifier(PageFrameBar(parts: parts, scroll: scroll, context: context, width: width))
        .environment(\.pageScroll, scroll)
        .environment(\.sduiInset, pad ? PadLayout.margin : inset)
        .environment(\.askForm, ask == nil ? nil : asked)
        .onChange(of: parts.ask != nil, initial: true) { _, asks in
            if let entry { navigation?.answering(asks, entry) }
        }
    }

    private var scrollAt: Int? { parts.content.firstIndex { $0.node.type == "scroll" } }

    /// The content scrolls by itself. The columns of a board move one by one, so the header and the tabs of a board stay.
    private var drawsItself: Bool { scrollAt == nil && parts.content.contains { $0.node.scrollsItself } }
    private var isBoard: Bool { parts.content.contains { $0.node.type == "board" } }

    @ViewBuilder
    private var content: some View {
        if drawsItself {
            heading
            rows
        } else {
            let index = scrollAt
            let above = index.map { Array(parts.content[..<$0]) } ?? parts.content
            let body = index.map { parts.content[$0].node }
            mainScroll(above, body: body)
            if let index { ForEach(parts.content[(index + 1)...]) { PageRest(node: $0.node, context: context) } }
        }
    }

    private func mainScroll(_ above: [SDUIChild], body: SDUINode?) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if let tabs = tabsBelow { PageTabs(node: tabs, context: context) }
                heading
                VStack(alignment: .leading, spacing: 12) {
                    ForEach(above) { SDUINodeView(node: $0.node, context: context) }
                    if let body { SDUIChildren(node: body, context: context) }
                }
                .padding(.vertical, 12)
            }
            .frame(maxWidth: pad && parts.isCard(context) ? PadLayout.cardColumn : .infinity, alignment: .topLeading)
            .frame(maxWidth: .infinity)
            .modifier(FillsScroll(on: (body ?? above.last?.node)?.centresEmpty == true))
        }
        .modifier(FactoryPageScroll())
        .onScrollGeometryChange(for: Double.self) { $0.contentOffset.y + $0.contentInsets.top } action: { _, now in scroll.moved(now) }
        .scrollDismissesKeyboard(.interactively)
        .dismissesLiveField()
        .environment(\.sduiInScroll, true)
    }

    private var rows: some View {
        ForEach(parts.content) { SDUINodeView(node: $0.node, context: context) }
            .environment(\.sduiFramed, true)
    }

    @ViewBuilder
    private var heading: some View {
        title
        if scroll.stateBelow {
            PageStateLines(header: parts.header)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, pad ? PadLayout.margin : 16)
                .padding(.top, 4)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("page.state")
        }
    }

    @ViewBuilder
    private var title: some View {
        if parts.number != nil, !parts.titleBelow {
            Text(parts.title)
                .font(.title2.weight(.bold))
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, pad ? PadLayout.margin : 16)
                .padding(.top, 8)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("page.title")
                .onGeometryChange(for: Double.self) { $0.size.height } action: { scroll.titleEnd = $0 }
        }
    }

    @ViewBuilder
    private var foot: some View {
        if let ask {
            let actions = ActionRow(buttons: ask.footSplit.buttons, context: context, spread: false)
                .environment(\.sduiForm, asked)
            if pad, let post = parts.post {
                let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: 0)) : AnyLayout(HStackLayout(spacing: 0))
                layout {
                    FloatingPost(form: post, context: context)
                    actions.padding(.trailing, 16).padding(.vertical, 8)
                }
            } else {
                PageActionBar { actions }
            }
        }
    }
}

struct PageRest: View {
    let node: SDUINode
    let context: SDUIContext

    @State private var height: CGFloat?

    var body: some View {
        if node.scrollsItself {
            SDUINodeView(node: node, context: context)
        } else {
            ScrollView {
                SDUINodeView(node: node, context: context)
                    .padding(.bottom, 12)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .scrollBounceBehavior(.basedOnSize)
            .scrollDismissesKeyboard(.interactively)
            .dismissesLiveField()
            .environment(\.sduiInScroll, true)
            .frame(maxHeight: height)
        }
    }
}

struct PageTabs: View {
    static let height = 52.0

    let node: SDUINode
    let context: SDUIContext

    var body: some View {
        TabsNode(node: node, context: context)
            .frame(height: Self.height)
            .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
            .accessibilityIdentifier("page.tabs")
    }
}

struct PageFrameBar: ViewModifier {
    let parts: PageParts
    let scroll: PageScroll
    let context: SDUIContext
    let width: Double

    @State private var confirming: SDUINode?
    @State private var stateWidth = 0.0
    @State private var barRoom = 0.0
    @Environment(\.sduiForm) private var form
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.sectionLine) private var sectionLine

    private static let tabs = 380.0
    private static let controls = 330.0

    static func fitsTabs(_ width: Double, _ type: DynamicTypeSize, badges: [SDUIHeaderBadge]) -> Bool {
        width >= tabs + controls + (type > .xLarge ? 190 : 100) + (badges.isEmpty ? 0 : 60)
    }

    private var tabs: SDUINode? { Self.fitsTabs(width, typeSize, badges: header.headerBadges()) ? parts.tabs : nil }

    private var room: Double { max(0, width - Self.controls) }

    /// A Backlog task draws its state itself.
    private var stateOverflows: Bool {
        let space = !pad ? barRoom : tabs == nil ? room : width - Self.tabs - Self.controls
        return context.layout != .task && space > 0 && stateWidth > space
    }

    private var header: SDUINode { parts.header }
    private var pad: Bool { PadLayout.on(sizeClass) }

    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    private var visibleButtons: [SDUIChild] {
        guard context.layout == .card, navigation?.listTab == .factory, navigation?.listShown == true else { return header.headerButtons }
        return header.headerButtons.filter { $0.node.id?.hasSuffix("/new") != true }
    }

    private var bar: [SDUIChild] {
        guard !typeSize.isAccessibilitySize else { return [] }
        let shown = Set(visibleButtons.map(\.id))
        return Array(header.headerBar.filter { shown.contains($0.id) && (pad || $0.node.bool("iconOnly") == true) }.prefix(2))
    }

    private var more: [SDUIChild] {
        let ids = Set(bar.map(\.id))
        return visibleButtons.filter { !ids.contains($0.id) }
    }

    private var line: String {
        if let name = parts.pageName { return name }
        guard let number = parts.number else { return parts.title }
        return scroll.titled && header.headerEpic == nil ? number + " · " + parts.title : number
    }

    func body(content: Content) -> some View {
        content
            .navigationTitle([parts.number, parts.title].compactMap(\.self).joined(separator: " "))
            .toolbarTitleDisplayMode(.inline)
            .preference(key: PageVoiceKey.self, value: true)
            .preference(key: SectionLineKey.self, value: true)
            .toolbar {
                if pad {
                    ToolbarItem(placement: .topBarLeading) { title }
                        .sharedBackgroundVisibility(.hidden)
                    ToolbarItem(placement: .principal) { Color.clear.frame(width: 1, height: 1).accessibilityHidden(true) }
                        .sharedBackgroundVisibility(.hidden)
                } else {
                    ToolbarItem(placement: .principal) {
                        title.frame(idealWidth: width, maxWidth: .infinity, alignment: leads ? .leading : .center)
                            .modifier(BarTitleRoom(beside: [width, bar.map(\.id), more.isEmpty]))
                            .onGeometryChange(for: Double.self) { $0.size.width } action: { barRoom = $0 }
                    }
                }
                ToolbarItemGroup(placement: .topBarTrailing) {
                    ForEach(bar) { child in
                        Button(child.node.string("label") ?? "", systemImage: child.node.string("icon") ?? "") { press(child.node) }
                            .disabled(child.node.bool("disabled") == true)
                    }
                }
                PageVoiceItem()
                ToolbarItem(placement: .topBarTrailing) {
                    if !more.isEmpty { HeaderMenu(buttons: more, press: press) }
                }
            }
            .modifier(HeaderConfirm(button: $confirming, context: context, form: form))
            .onChange(of: stateOverflows, initial: true) { _, wide in scroll.stateBelow = wide }
    }

    private var leads: Bool { pad || parts.isCard(context) }

    /// A page of a card says the number of the card under its name.
    private var stateLine: Text? {
        guard parts.pageName != nil, let number = parts.number else { return header.headerStateLine }
        let card = Text(number).foregroundStyle(Color.captionInk)
        return header.headerStateLine.map { Text("\($0)\(Text(" · ").foregroundStyle(Color.captionInk))\(card)") } ?? card
    }

    private var title: some View {
        HStack(spacing: 16) {
            VStack(alignment: leads ? .leading : .center, spacing: 1) {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    Text(line)
                        .font(.headline)
                        .lineLimit(1)
                        .contentTransition(.opacity)
                        .animation(.easeOut(duration: 0.2), value: scroll.titled)
                        .accessibilityIdentifier("page.barTitle")
                    if let epic = header.headerEpic, parts.pageName == nil { EpicLink(epic: epic).font(.subheadline) }
                }
                if !scroll.stateBelow, let words = stateLine {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        words
                            .lineLimit(1)
                            .accessibilityIdentifier("page.state")
                        if let epic = header.headerEpic, parts.pageName != nil { EpicLink(epic: epic) }
                    }
                    .font(.caption)
                }
                if let sectionLine {
                    // It hangs below the two lines and takes no height, so the title stays where it is without it.
                    Text(sectionLine)
                        .font(.caption2)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(height: 0, alignment: .top)
                        .padding(.top, -1)
                        .accessibilityIdentifier("page.section")
                }
            }
            .background(alignment: .leading) {
                if let words = stateLine {
                    words
                        .font(.caption)
                        .lineLimit(1)
                        .fixedSize()
                        .hidden()
                        .onGeometryChange(for: Double.self) { $0.size.width } action: { stateWidth = $0 }
                }
            }
            .frame(width: pad && tabs == nil ? room : nil, alignment: .leading)
            .frame(maxWidth: pad && tabs != nil ? width - Self.tabs - Self.controls : nil, alignment: .leading)
            .fixedSize(horizontal: pad, vertical: false)
            if pad, let tabs {
                TabsNode(node: tabs, context: context)
                    .environment(\.sduiInset, 0)
                    .frame(width: Self.tabs)
                    .accessibilityIdentifier("page.tabs")
            }
        }
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
    }

    private func press(_ button: SDUINode) {
        if button.confirmation() != nil { confirming = button } else { SDUIPress.run(button, context: context, form: form) }
    }
}

/// The state of a header that is too wide for the bar: the state on its own line, then the meta and the badges as whole units.
private struct PageStateLines: View {
    let header: SDUINode

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let state = header.headerState {
                UnitLine(text: state.words).foregroundStyle(Color.tone(state.tone) ?? Color.captionInk)
            }
            let meta = header.string("meta") ?? ""
            let badges = header.headerBadges()
            if !meta.isEmpty || !badges.isEmpty {
                FlowLayout(spacing: 6, centred: true) {
                    if !meta.isEmpty {
                        UnitLine(text: meta).foregroundStyle(Color.captionInk)
                    }
                    ForEach(Array(badges.enumerated()), id: \.offset) { _, badge in
                        BadgeView(text: badge.text, tone: badge.tone)
                    }
                }
            }
        }
        .font(.footnote)
    }
}

private extension SDUIHeaderState {
    var words: String { [place, text].compactMap(\.self).joined(separator: " · ") }
}

private extension SDUINode {
    /// State, meta and badges of a page header, as one line.
    var headerStateLine: Text? {
        let state = headerState.map { state in Text(state.words).foregroundStyle(Color.tone(state.tone) ?? Color.captionInk) }
        let meta = string("meta").flatMap { $0.isEmpty ? nil : Text($0).foregroundStyle(Color.captionInk) }
        let badges = headerBadges().map { Text($0.text).foregroundStyle(Color.tone($0.tone) ?? Color.captionInk) }
        let words = [state, meta].compactMap(\.self) + badges
        return words.dropFirst().reduce(words.first) { line, word in line.map { Text("\($0)\(Text(" · ").foregroundStyle(Color.captionInk))\(word)") } }
    }
}

struct HeaderConfirm: ViewModifier {
    @Binding var button: SDUINode?
    let context: SDUIContext
    let form: SDUIFormState?

    func body(content: Content) -> some View {
        content.alert(button?.confirmation() ?? "", isPresented: Binding(get: { button != nil }, set: { if !$0 { button = nil } }), presenting: button) { button in
            Button(button.confirmActionTitle(), role: button.string("variant") == "danger" ? .destructive : nil) { SDUIPress.run(button, context: context, form: form) }
            Button("Cancel", role: .cancel) {}
        } message: { button in
            if let message = button.confirmMessage() { Text(message) }
        }
    }
}

struct HeaderMenuItems: View {
    let buttons: [SDUIChild]
    let press: (SDUINode) -> Void

    var body: some View {
        ForEach(Array(buttons.menuGroups { $0.node.menuWords?.group }.enumerated()), id: \.offset) { _, group in
            SwiftUI.Section {
                ForEach(group) { row($0.node) }
            }
        }
    }

    @ViewBuilder
    private func row(_ node: SDUINode) -> some View {
        let words = node.menuWords
        SwiftUI.Group {
            if let checked = words?.checked {
                Toggle(isOn: Binding(get: { checked }, set: { _ in press(node) })) { label(node, words) }
            } else {
                Button(role: node.string("variant") == "danger" ? .destructive : nil) { press(node) } label: { label(node, words) }
            }
        }
        .disabled(node.bool("disabled") == true)
    }

    @ViewBuilder
    private func label(_ node: SDUINode, _ words: SDUIMenuWords?) -> some View {
        Text(words?.label ?? node.string("label") ?? "")
        if let detail = words?.detail { Text(detail) }
        if let icon = node.string("icon") { Image(systemName: icon) }
    }
}

private struct HeaderMenu: View {
    let buttons: [SDUIChild]
    let press: (SDUINode) -> Void

    var body: some View {
        Menu {
            ShowInButton()
            HeaderMenuItems(buttons: buttons, press: press)
        } label: {
            Image(systemName: "ellipsis")
        }
        .accessibilityLabel("More Actions")
    }
}
