import SwiftUI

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

    var ask: SDUINode? { content.lazy.compactMap { Self.ask(in: $0.node) }.first }

    private static func ask(in node: SDUINode) -> SDUINode? {
        let node = node.newest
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
    static let slack = 24.0

    private(set) var titled = false
    private(set) var away = false
    @ObservationIgnored var titleEnd = Double.infinity

    func moved(_ offset: Double, past end: Double? = nil) {
        set(\.titled, offset > end ?? titleEnd)
    }

    func roams(_ offset: Double, room: Double) {
        if offset > Self.slack, room > 2 * PageTabs.height {
            set(\.away, true)
        } else if offset <= 0 {
            set(\.away, false)
        }
    }

    private func set(_ key: ReferenceWritableKeyPath<PageScroll, Bool>, _ value: Bool) {
        if self[keyPath: key] != value { self[keyPath: key] = value }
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
    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    private var pad: Bool { PadLayout.on(sizeClass) }
    private var ask: SDUINode? { pad ? nil : parts.ask }
    private var tabsBelow: SDUINode? { pad && PageFrameBar.fitsTabs(width, typeSize, badges: parts.header.headerBadges()) ? nil : parts.tabs }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if roams, let tabs = tabsBelow {
                PageTabs(node: tabs, context: context)
                    .frame(height: scroll.away ? 0 : PageTabs.height, alignment: .bottom)
                    .clipped()
                    .opacity(scroll.away ? 0 : 1)
                    .accessibilityHidden(scroll.away)
                    .animation(.easeOut(duration: 0.2), value: scroll.away)
            }
            content
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .safeAreaInset(edge: .bottom, spacing: 0) { foot }
        .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
        .modifier(PageFrameBar(parts: parts, scroll: scroll, context: context, width: width))
        .environment(\.pageScroll, scroll)
        .environment(\.askForm, ask == nil ? nil : asked)
        .onChange(of: ask != nil, initial: true) { _, asks in
            if let entry { navigation?.answering(asks, entry) }
        }
    }

    private var scrollAt: Int? { parts.content.firstIndex { $0.node.type == "scroll" } }

    private var roams: Bool { scrollAt == nil && parts.content.contains { $0.node.scrollsItself } }

    @ViewBuilder
    private var content: some View {
        if roams {
            title
            ForEach(parts.content) { SDUINodeView(node: $0.node, context: context) }
                .environment(\.sduiFramed, true)
        } else {
            let index = scrollAt
            let above = index.map { Array(parts.content[..<$0]) } ?? parts.content
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let tabs = tabsBelow { PageTabs(node: tabs, context: context) }
                    title
                    VStack(alignment: .leading, spacing: 12) {
                        ForEach(above) { SDUINodeView(node: $0.node, context: context) }
                        if let index { SDUIChildren(node: parts.content[index].node, context: context) }
                    }
                    .padding(.vertical, 12)
                }
                .frame(maxWidth: .infinity, alignment: .topLeading)
            }
            .onScrollGeometryChange(for: Double.self) { $0.contentOffset.y + $0.contentInsets.top } action: { _, now in scroll.moved(now) }
            .scrollDismissesKeyboard(.interactively)
            .dismissesLiveField()
            .environment(\.sduiInScroll, true)
            if let index { ForEach(parts.content[(index + 1)...]) { PageRest(node: $0.node, context: context) } }
        }
    }

    @ViewBuilder
    private var title: some View {
        if parts.number != nil {
            Text(parts.title)
                .font(.title2.weight(.bold))
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.top, 8)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("page.title")
                .onGeometryChange(for: Double.self) { $0.size.height } action: { scroll.titleEnd = $0 }
        }
    }

    @ViewBuilder
    private var foot: some View {
        if let ask {
            PageActionBar { ActionRow(buttons: ask.footSplit.buttons, context: context, spread: false) }
                .environment(\.sduiForm, asked)
        } else if let post = parts.post {
            FloatingPost(form: post, context: context)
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
    @Environment(\.sduiForm) private var form
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dynamicTypeSize) private var typeSize

    private static let tabs = 380.0
    private static let controls = 330.0

    private static let widest = 420.0

    static func fitsTabs(_ width: Double, _ type: DynamicTypeSize, badges: [SDUIHeaderBadge]) -> Bool {
        width >= tabs + controls + (type > .xLarge ? 190 : 100) + (badges.isEmpty ? 0 : 60)
    }

    private var tabs: SDUINode? { Self.fitsTabs(width, typeSize, badges: header.headerBadges()) ? parts.tabs : nil }

    private var room: Double { min(Self.widest, max(0, width - Self.controls)) }

    private var header: SDUINode { parts.header }
    private var pad: Bool { PadLayout.on(sizeClass) }

    private var bar: [SDUIChild] {
        Array(header.headerBar.filter { pad || $0.node.bool("iconOnly") == true }.prefix(2))
    }

    private var more: [SDUIChild] {
        let ids = Set(bar.map(\.id))
        return header.headerButtons.filter { !ids.contains($0.id) }
    }

    private var line: String {
        guard let number = parts.number else { return parts.title }
        return scroll.titled ? number + " · " + parts.title : number
    }

    func body(content: Content) -> some View {
        content
            .navigationTitle([parts.number, parts.title].compactMap(\.self).joined(separator: " "))
            .toolbarTitleDisplayMode(.inline)
            .preference(key: PageVoiceKey.self, value: true)
            .toolbar {
                if pad {
                    ToolbarItem(placement: .topBarLeading) { title }
                        .sharedBackgroundVisibility(.hidden)
                    ToolbarItem(placement: .principal) { Color.clear.frame(width: 1, height: 1).accessibilityHidden(true) }
                        .sharedBackgroundVisibility(.hidden)
                } else {
                    ToolbarItem(placement: .principal) { title.frame(idealWidth: width, maxWidth: .infinity, alignment: .leading) }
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
    }

    private var title: some View {
        HStack(spacing: 16) {
            VStack(alignment: .leading, spacing: 1) {
                Text(line)
                    .font(.headline)
                    .lineLimit(1)
                    .contentTransition(.opacity)
                    .animation(.easeOut(duration: 0.2), value: scroll.titled)
                    .accessibilityIdentifier("page.barTitle")
                if let words = below {
                    words
                        .font(.caption)
                        .lineLimit(1)
                        .accessibilityIdentifier("page.state")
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

    private var below: Text? {
        let state = header.headerState.map { state in Text([state.place, state.text].compactMap(\.self).joined(separator: " · ")).foregroundStyle(Color.tone(state.tone) ?? Color.captionInk) }
        let meta = header.string("meta").flatMap { $0.isEmpty ? nil : Text($0).foregroundStyle(Color.captionInk) }
        let badges = header.headerBadges().map { Text($0.text).foregroundStyle(Color.tone($0.tone) ?? Color.captionInk) }
        let words = [state, meta].compactMap(\.self) + badges
        return words.dropFirst().reduce(words.first) { line, word in line.map { Text("\($0)\(Text(" · ").foregroundStyle(Color.captionInk))\(word)") } }
    }

    private func press(_ button: SDUINode) {
        if button.confirmation() != nil { confirming = button } else { SDUIPress.run(button, context: context, form: form) }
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
