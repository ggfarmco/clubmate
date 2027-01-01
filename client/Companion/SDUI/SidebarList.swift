import SwiftUI

import ClubmateClient
import CompanionKit

/// What the list of a tab shows around the tree of its plugin.
struct TabListPage {
    let tab: CompanionTab
    var model: ScreenModel?
    /// The words above the rows and the chips that filter them.
    var isWhole = false
    var queued: [ClubmateClient.QueuedAction] = []
    var note: String?
    var usage: PluginContext?
    var refresh: (@Sendable () async -> Void)?
}

struct SidebarParts {
    private(set) var tree: SDUINode?
    private(set) var search: SDUINode?
    private(set) var actions: [SDUINode] = []
    private(set) var rest: [SDUINode] = []
    private(set) var filters: SDUINode?
    private(set) var empty: SDUINode?
    private(set) var notes: [String] = []
    private(set) var tail: [String] = []

    init(_ node: SDUINode) {
        collect(node)
    }

    private mutating func collect(_ node: SDUINode) {
        switch node.type {
        case "tabs":
            filters = node
        case "stack" where node.string("direction") == "horizontal" && node.children.contains { $0.type == "tabs" }:
            filters = node
        case "empty":
            empty = node
        case "stack", "scroll":
            node.children.forEach { collect($0) }
        case "tree" where tree == nil:
            tree = node
        case "textField" where search == nil:
            search = node
        case "button":
            actions.append(node)
        case "text":
            if let text = node.string("text"), !text.isEmpty { if tree == nil { notes.append(text) } else { tail.append(text) } }
        case "spacer", "divider":
            break
        default:
            rest.append(node)
        }
    }
}

struct SidebarTreeSection: Identifiable {
    struct Row: Identifiable {
        let item: SDUITreeItem
        let depth: Int
        var page = false

        var id: String { (page ? "page:" : "") + item.id }
    }

    let id: String
    let head: SDUITreeItem?
    let rows: [Row]

    static func build(_ items: [SDUITreeItem]) -> [SidebarTreeSection] {
        var sections: [SidebarTreeSection] = []
        var loose: [Row] = []
        func flush() {
            guard let first = loose.first else { return }
            sections.append(SidebarTreeSection(id: "loose:" + first.id, head: nil, rows: loose))
            loose = []
        }
        for item in items {
            guard item.hasChildren else {
                loose.append(Row(item: item, depth: 0))
                continue
            }
            flush()
            let own = item.opensPage ? [Row(item: item, depth: 0, page: true)] : []
            sections.append(SidebarTreeSection(id: item.id, head: item, rows: own + rows(item.shownChildren, depth: 0)))
        }
        flush()
        return sections
    }

    private static func rows(_ items: [SDUITreeItem], depth: Int) -> [Row] {
        items.flatMap { [Row(item: $0, depth: depth)] + ($0.hasChildren ? rows($0.shownChildren, depth: depth + 1) : []) }
    }
}

struct SidebarList: View {
    let node: SDUINode
    let context: SDUIContext
    let connection: ComputerConnection
    var page = TabListPage(tab: .wiki)
    @Environment(AppNavigation.self) private var navigation
    @State private var selected: String?
    @State private var choice: MenuChoice?
    @State private var query = ""
    @State private var pending: Task<Void, Never>?

    var body: some View {
        let parts = SidebarParts(node)
        let sections = parts.tree.map { SidebarTreeSection.build($0.treeItems()) } ?? []
        List {
            TabListRows {
                if let usage = page.usage { ListHeader(context: usage) }
                OfflineRow(connection: connection)
                if page.isWhole { above(parts) }
                Group {
                    if let tree = parts.tree {
                        ForEach(sections) { section in
                            Section {
                                ForEach(section.rows) { row in
                                    rowView(row, tree: tree, ring: page.isWhole && section.head?.fixed == true)
                                }
                            } header: {
                                if let head = section.head {
                                    header(head, tree: tree)
                                }
                            } footer: {
                                if page.isWhole, let head = section.head, head.fixed, let first = section.rows.first {
                                    Text("Return opens #\(first.item.id)")
                                        .foregroundStyle(Color.captionInk)
                                }
                            }
                        }
                    }
                    if page.isWhole {
                        ForEach(parts.tail, id: \.self) { quiet($0) }
                    }
                    ForEach(Array(parts.rest.enumerated()), id: \.offset) { _, rest in
                        Section {
                            SDUINodeView(node: rest, context: context)
                                .listRowInsets(EdgeInsets())
                                .bareRow()
                        }
                    }
                }
                .dimmed(connection)
            }
        }
        .columnList()
        .contentMargins(.top, page.isWhole ? 8 : nil, for: .scrollContent)
        .modifier(PullToRefresh(refresh: page.refresh))
        .overlay {
            if let empty = parts.empty { SDUINodeView(node: empty, context: context) }
        }
        .tabSearch(page.tab, text: Binding(get: { query }, set: { typed($0, node: parts.search) }), prompt: parts.search?.string("placeholder") ?? "Search")
        .onSubmit(of: .search) {
            if let model = page.model, page.isWhole, let task = model.defaultParam, !task.isEmpty, parts.search?.string("value") == query {
                navigation.select(task, tab: page.tab)
            } else {
                send(query, node: parts.search)
            }
        }
        .dismissesLiveField()
        .menuConfirm($choice, node: parts.tree ?? node, context: context)
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                ForEach(Array(parts.actions.enumerated()), id: \.offset) { _, action in
                    if action.menuWords?.detail != nil {
                        Menu(action.string("label") ?? "", systemImage: action.string("icon") ?? "") {
                            HeaderMenuItems(buttons: SDUINode(type: "stack", children: [action]).identifiedChildren) { _ in }
                        }
                        .tint(Color.faint)
                    } else {
                        Button(action.string("label") ?? "", systemImage: action.string("icon") ?? "") {
                            SDUIPress.run(action, context: context, form: nil)
                        }
                        .disabled(action.bool("disabled") == true || !connection.canWrite)
                    }
                }
            }
        }
        .onChange(of: parts.tree?.string("selected"), initial: true) { _, value in
            selected = value
        }
        .onChange(of: parts.search?.string("value"), initial: true) { _, value in
            if pending == nil { query = value ?? "" }
        }
    }

    @ViewBuilder
    private func above(_ parts: SidebarParts) -> some View {
        if let note = page.note { quiet(note) }
        if !page.queued.isEmpty, query.isEmpty {
            Section(OutboxWords.title) {
                ForEach(page.queued) { QueueEntryRow(entry: $0).columnRow() }
            }
        }
        if let filters = parts.filters {
            Section {
                SDUINodeView(node: filters, context: context)
                    .environment(\.sduiInset, 0)
                    .environment(\.sduiChipRow, true)
                    .listRowInsets(EdgeInsets())
                    .bareRow()
            }
            .listSectionSpacing(4)
        }
        ForEach(parts.notes, id: \.self) { quiet($0) }
    }

    private func quiet(_ text: String) -> some View {
        Section {
            Text(text)
                .font(.subheadline)
                .foregroundStyle(Color.captionInk)
                .bareRow()
        }
    }

    private func typed(_ value: String, node: SDUINode?) {
        guard value != query else { return }
        query = value
        pending?.cancel()
        pending = Task {
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled else { return }
            send(value, node: node)
        }
    }

    private func send(_ value: String, node: SDUINode?) {
        pending?.cancel()
        pending = nil
        guard let node else { return }
        context.run { await $0.fire(node, .submit(.string(value))) }
    }

    private func header(_ item: SDUITreeItem, tree: SDUINode) -> some View {
        Button {
            guard item.foldable else { return }
            context.run { await $0.fire(tree, item.expanded ? .collapse(item.id) : .expand(item.id)) }
        } label: {
            HStack {
                Text(count(item).map { "\(item.item.label) · \($0)" } ?? item.item.label)
                Spacer()
                if item.foldable {
                    Image(systemName: "chevron.right")
                        .rotationEffect(.degrees(item.expanded ? 90 : 0))
                }
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(item.item.label)
        .accessibilityValue(item.foldable ? item.expanded ? "Expanded" : "Collapsed" : "")
    }

    private func count(_ item: SDUITreeItem) -> String? {
        if let detail = item.item.detail, !detail.isEmpty { return detail }
        return item.expanded ? String(item.children.count) : nil
    }

    @ViewBuilder
    private func rowView(_ row: SidebarTreeSection.Row, tree: SDUINode, ring: Bool = false) -> some View {
        let item = row.item
        let folder = item.hasChildren && !row.page
        Group {
            if folder && item.opensPage {
                HStack(spacing: 0) {
                    Button { tap(item, tree: tree) } label: {
                        SidebarTreeRow(item: item, depth: row.depth, trailing: .none)
                    }
                    .buttonStyle(.borderless)
                    if item.foldable {
                        Button {
                            context.run { await $0.fire(tree, item.expanded ? .collapse(item.id) : .expand(item.id)) }
                        } label: {
                            FoldChevron(expanded: item.expanded)
                                .frame(width: 32, height: 44)
                                .contentShape(.rect)
                        }
                        .buttonStyle(.borderless)
                        .accessibilityLabel(item.expanded ? "Collapse \(item.item.label)" : "Expand \(item.item.label)")
                    }
                }
            } else {
                Button {
                    if row.page {
                        selected = item.target
                        context.run { await $0.select(tree, item.target, activity: item.item.activity) }
                    } else {
                        tap(item, tree: tree)
                    }
                } label: {
                    SidebarTreeRow(item: item, depth: row.depth, trailing: folder ? (item.fixed ? .none : .fold(item.expanded)) : .chevron)
                }
                .foregroundStyle(.primary)
            }
        }
        .listRowDensity()
        .columnRow(selected: !folder && item.target == selected, ring: ring)
        .itemMenu(tree.rowMenu(item)) { context.choose($0, item: item.target, in: tree, confirm: &choice) }
    }

    private func tap(_ item: SDUITreeItem, tree: SDUINode) {
        switch item.tap {
        case .select(let target):
            if !item.action { selected = target }
            context.run { await $0.select(tree, target, activity: item.item.activity) }
        case .open(let target, let unfold):
            selected = target
            context.run { context in
                await context.select(tree, target, activity: item.item.activity)
                if unfold { await context.fire(tree, .expand(item.id)) }
            }
        case .fold(let expand):
            context.run { await $0.fire(tree, expand ? .expand(item.id) : .collapse(item.id)) }
        case .none:
            break
        }
    }
}

struct SidebarTreeRow: View {
    enum Trailing: Equatable {
        case none
        case chevron
        case fold(Bool)
    }

    let item: SDUITreeItem
    let depth: Int
    let trailing: Trailing
    @Environment(\.horizontalSizeClass) private var sizeClass

    private var pad: Bool { PadLayout.on(sizeClass) }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            RowIcon(systemImage: icon, tint: Color.tone(item.item.tone), fill: Color.toneFill(item.item.tone)?.opacity(0.18))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(item.item.label)
                    .lineLimit(pad ? 1 : 2)
                    .truncationMode(item.item.truncate.mode)
                    .foregroundStyle(item.faint ? AnyShapeStyle(.tertiary) : AnyShapeStyle(item.muted ? Color.captionInk : Color.text))
                if !pad || item.touchDetail != nil, let subtitle {
                    subtitle
                        .font(.subheadline)
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            switch trailing {
            case .none:
                EmptyView()
            case .chevron:
                if !pad {
                    RowChevron()
                        .environment(\.rowFaintInk, .faint)
                        .frame(height: 22)
                }
            case .fold(let expanded):
                FoldChevron(expanded: expanded)
                    .frame(height: 22)
            }
        }
        .frame(minHeight: 44)
        .padding(.leading, CGFloat(depth) * 24)
        .contentShape(.rect)
    }

    private var icon: String {
        if let icon = item.item.icon, !icon.isEmpty { return icon }
        return item.hasChildren ? "folder" : "doc.text"
    }

    private var subtitle: Text? {
        var parts: [Text] = []
        if let detail = item.touchDetail {
            parts += item.badges.map { Text($0.text).foregroundStyle(Color.tone($0.tone) ?? Color.captionInk) }
            return joined(parts + [Text(detail).foregroundStyle(Color.captionInk)])
        }
        if let detail = item.item.detail, !detail.isEmpty, !item.hasChildren || item.opensPage {
            parts.append(Text(detail).foregroundStyle(Color.tone(item.detailTone) ?? Color.captionInk))
        }
        parts += item.badges.map { Text($0.text).foregroundStyle(Color.tone($0.tone) ?? Color.captionInk) }
        return joined(parts)
    }

    private func joined(_ parts: [Text]) -> Text? {
        guard let first = parts.first else { return nil }
        return parts.dropFirst().reduce(first) { $0 + Text(" · ").foregroundStyle(Color.captionInk) + $1 }
    }
}

struct FoldChevron: View {
    let expanded: Bool

    var body: some View {
        Image(systemName: "chevron.right")
            .font(.footnote.weight(.semibold))
            .foregroundStyle(.tertiary)
            .rotationEffect(.degrees(expanded ? 90 : 0))
            // The list animates the update of its cell also when the change itself has no animation.
            .transaction { if UIAccessibility.isReduceMotionEnabled { $0.animation = nil } }
            .accessibilityHidden(true)
    }
}

struct PullToRefresh: ViewModifier {
    let refresh: (@Sendable () async -> Void)?

    func body(content: Content) -> some View {
        if let refresh { content.refreshable { await refresh() } } else { content }
    }
}
