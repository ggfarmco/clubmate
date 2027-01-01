import AppKit
import SwiftUI

import ClubmateKit
import ClubmateShared

struct TabsNodeView: View {
    let node: SDUINode

    private static let wrapCount = 3

    @State private var selected = ""
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.keysHandle) private var keysHandle
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.sduiGutter) private var gutter
    @Environment(\.theme) private var theme

    var body: some View {
        let items = node.items()
        Group {
            if items.count > Self.wrapCount, !segmented {
                FlowLayout(spacing: theme.spacing.s) { chipButtons(items, compact: false) }
            } else {
                ViewThatFits(in: .horizontal) {
                    chips(items, compact: false)
                    chips(items, compact: true)
                    ScrollViewReader { proxy in
                        ScrollView(.horizontal, showsIndicators: false) {
                            chips(items, compact: true)
                        }
                        .clipped()
                        .onChange(of: selected, initial: true) { _, id in
                            proxy.scrollTo(id)
                        }
                    }
                }
            }
        }
        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
        .padding(.vertical, gutter ? theme.spacing.s : 0)
        .onChange(of: node, initial: true) { _, value in
            selected = value.string("selected") ?? ""
        }
    }

    private var segmented: Bool { node.bool("segmented") == true }

    @ViewBuilder
    private func chips(_ items: [SDUIItem], compact: Bool) -> some View {
        if segmented {
            HStack(spacing: Self.segmentGap) {
                chipButtons(items, compact: compact)
            }
            .padding(Self.segmentGap)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.hover))
            .fixedSize()
        } else {
            HStack(spacing: theme.spacing.s) {
                chipButtons(items, compact: compact)
            }
            .fixedSize()
        }
    }

    private static let segmentGap: CGFloat = 2

    private func combos(_ item: SDUIItem) -> [KeyCombo] {
        ShortcutOverrides.shared.combos(item.shortcut, slot: dispatch.slot).filter { KeysScope.owns($0, inside: keysHandle != nil, focused: keysFocused) }
    }

    private func chipButtons(_ items: [SDUIItem], compact: Bool) -> some View {
        ForEach(items) { item in
            TabButton(item: item, compact: compact, selected: item.id == selected, segmented: segmented) {
                selected = item.id
                dispatch(node, .select(item.id))
            }
            .id(item.id)
            .keyMonitor(active: !combos(item).isEmpty) { event in
                guard combos(item).contains(where: { $0.fires(on: event) }) else { return false }
                selected = item.id
                dispatch(node, .select(item.id))
                return true
            }
        }
    }
}

struct TabButton: View {
    let item: SDUIItem
    let compact: Bool
    let selected: Bool
    var segmented = false
    let action: () -> Void

    @State private var hovering = false
    @State private var keyboardFocus = false
    @FocusState private var focused: Bool
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    var body: some View {
        let ink = theme.tone(item.tone)
        let icon = compact || segmented ? item.icon.flatMap { $0.isEmpty ? nil : $0 } : nil
        let shape = segmented ? AnyShape(RoundedRectangle(cornerRadius: theme.radius.s)) : AnyShape(Capsule())
        Button(action: action) {
            HStack(spacing: theme.spacing.s) {
                if let icon {
                    Image(systemName: SymbolName.resolve(icon))
                }
                if icon == nil || segmented {
                    Text(item.label)
                }
                if let badge = item.badge {
                    Text(badge).monospacedDigit()
                }
            }
            .font(theme.uiSmall)
            .lineLimit(1)
            .foregroundStyle(ink ?? (selected || hovering ? theme.foreground : theme.text2))
            .padding(.horizontal, theme.spacing.l)
            .frame(height: theme.rowHeight)
            .background(shape.fill(fill))
            .overlay {
                if keyboardFocus && focused {
                    shape
                        .stroke(theme.accent, lineWidth: theme.focusRing)
                        .padding(-ButtonNodeView.ringGap)
                }
            }
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .focusable(interactions: .activate)
        .focusEffectDisabled()
        .focused($focused)
        .onChange(of: focused) { _, now in
            keyboardFocus = now && !ButtonNodeView.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
        }
        .onKeyPress(keys: [.space, .return]) { _ in
            action()
            return .handled
        }
        .help(KeyEntryLabel.tooltip(item.label, key: ShortcutOverrides.shared.label(item.hint ?? (quietKeys ? item.shortcut : nil), slot: dispatch.slot)))
        .accessibilityLabel([item.label, item.badge].compactMap { $0 }.joined(separator: " "))
        .accessibilityAddTraits(selected ? .isSelected : [])
        .onHover { hovering = $0 }
        .testRow(item.id, label: item.label, selected: selected, focused: keyboardFocus && focused, hovered: hovering)
    }

    private var tint: Color? {
        switch Roles.canonicalTone(item.tone) {
        case "warning": theme.toneFill(item.tone)
        default: theme.tone(item.tone)
        }
    }

    private var fill: Color {
        if let tint { return selected ? theme.toneBorder(tint) : theme.toneBg(tint) }
        if segmented { return selected ? theme.pressed : hovering ? theme.hover : .clear }
        return selected || hovering ? theme.pressed : theme.hover
    }
}

struct ListNodeView: View {
    let node: SDUINode
    private let allItems: [SDUIItem]

    init(node: SDUINode) {
        self.node = node
        allItems = node.items()
    }

    @State private var selected: String?
    @State private var cursor: String?
    @State private var query = ""
    @State private var search: Task<Void, Never>?
    @State private var order: [String] = []
    @FocusState private var focused: Bool
    @FocusState private var filterFocused: Bool
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.keysHandle) private var keysHandle
    @Environment(\.focusRouter) private var router
    @Environment(\.sidebarSide) private var side
    @Environment(\.sidebarSlot) private var sidebarSlot
    @Environment(\.rowText) private var inset
    @Environment(\.sduiFocusSlot) private var focusSlot
    @Environment(\.sidebarRowPicked) private var rowPicked
    @Environment(\.sduiPopover) private var popover
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.keysRefocus) private var keysRefocus
    @Environment(\.sduiSheet) private var sheet
    @Environment(\.sduiUnderRow) private var underRow
    @Environment(\.openConnections) private var openConnections
    @Environment(\.theme) private var theme

    private var sheetRow: Bool { sheet && !underRow }

    private var routedSlot: String? {
        sidebarSlot ?? focusSlot ?? (picking && ChatColumn.section(ofSlot: dispatch.slot) != nil ? dispatch.slot : nil)
    }

    private var picking: Bool { node.string("focus") != nil }

    private var searches: Bool { node.listFilter()?.action != nil }

    private var filterAnchor: String { (node.id ?? "") + "/filter" }

    private var pageCursor: Bool { node.bool("keyCursor") == true }

    private var formList: Bool { picking && popover == nil && sidebarSlot == nil && keysHandle != nil }

    private var starting: Bool {
        rowPicked != nil && rows.contains { $0.activity.map { ActivityID.kind(of: $0) != .page } == true }
    }

    private var current: String? { rowPicked?.shown(in: allItems) ?? (node.pickLocal && rowPicked == nil ? nil : node.string("selected")) }

    private var marked: String? { selected == nil && current == nil ? node.string("marked") : nil }

    private func picksLocally(_ activity: String?) -> Bool {
        node.pickLocal && !picking && popover == nil && rowPicked != nil && activity != nil
    }

    private var filter: SDUIListFilter? {
        guard let filter = node.listFilter(), filter.shown(rows: items.filter { !$0.section }.count) else { return nil }
        return filter
    }

    private var items: [SDUIItem] {
        let all = SDUIItem.keeping(order, allItems.filter { !$0.phoneOnly })
        guard let rowPicked, all.contains(where: { $0.hiddenOn != nil }) else { return all }
        return SDUIItem.visible(all, on: rowPicked.page ?? all.first { $0.id == node.string("marked") }?.activity)
    }

    private var shownItems: [SDUIItem] {
        guard filter != nil, !searches, !query.trimmingCharacters(in: .whitespaces).isEmpty else { return items }
        var shown: [SDUIItem] = []
        var heading: SDUIItem?
        for item in items {
            if item.section {
                heading = item
            } else if SDUIListFilter.matches(item, query) {
                if let pending = heading {
                    shown.append(pending)
                    heading = nil
                }
                shown.append(item)
            }
        }
        return shown
    }

    private var create: SDUIListCreate? { node.listCreate() }

    private var createItem: SDUIItem? {
        guard let create else { return nil }
        let empty = query.trimmingCharacters(in: .whitespaces).isEmpty
        var fields: [String: JSONValue] = ["id": .string(SDUIPopover.createCursor), "label": .string(create.label(for: query)), "icon": .string("plus"), "disabled": .bool(empty)]
        if empty, let hint = create.hint { fields["detail"] = .string(hint) }
        if let footer = create.footer { fields["footer"] = .string(footer) }
        return SDUIItem(.object(fields))
    }

    private var rows: [SDUIItem] { shownItems.filter { !$0.section } + (createItem.map { [$0] } ?? []) }

    private var drawn: [SDUIItem] { shownItems + (createItem.map { [$0] } ?? []) }

    private var scrollCap: CGFloat? {
        guard popover != nil, picking else { return nil }
        let window = NSApp.mainWindow?.frame.height ?? NSScreen.main?.visibleFrame.height ?? 800
        let cap = max(theme.rowHeight * 4, window - Self.windowMargin - Self.chromeAllowance)
        return min(cap, CGFloat(drawn.count) * theme.rowHeight + theme.spacing.m)
    }

    private static let windowMargin: CGFloat = 80
    private static let chromeAllowance: CGFloat = 200

    private var active: Bool { pageCursor ? keysFocused && node.bool("cursorIdle") != true : focused || searches && filterFocused }

    @ViewBuilder var body: some View {
        if allItems.contains(where: { $0.grid != nil }) {
            GridRowsView(node: node)
        } else if pageCursor {
            pagedRows
        } else if node.keepsOrder {
            rowsBody
                .onChange(of: allItems.map(\.id), initial: true) { order = SDUIItem.keeping(order, allItems).map(\.id) }
        } else {
            rowsBody
        }
    }

    private var people: Bool { allItems.contains { !$0.devices.isEmpty } }

    private var chevrons: Bool { openConnections != nil && allItems.contains { $0.devices.contains(where: \.opensConnections) } }

    private var pagedRows: some View {
        rowStack
            .onChange(of: node.string("focus"), initial: true) { _, value in
                cursor = value
                if let value { scroll?.scrollTo(value) }
            }
    }

    @ViewBuilder private var rowStack: some View {
        let items = drawn
        let leadWidth = EventRow.leadWidth(items, widest: node.string("lead"), theme: theme)
        // Sidebar actions are often lists of one. They do not need a lazy layout.
        if items.count == 1, let item = items.first {
            row(item, first: true, ruled: false, leadWidth: leadWidth)
        } else {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(Array(items.enumerated()), id: \.element.id) { index, item in
                    row(item, first: index == 0, ruled: index > 0 && !items[index - 1].section, leadWidth: leadWidth)
                }
            }
        }
    }

    @ViewBuilder private func row(_ item: SDUIItem, first: Bool, ruled: Bool, leadWidth: CGFloat?) -> some View {
        if item.section {
            SectionRow(item: item, first: first).id(item.id)
        } else {
            listRow(item, leadWidth: leadWidth, ruled: ruled)
        }
    }

    @ViewBuilder private var selectableRows: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let filter {
                filterField(filter)
                    .id(filterAnchor)
            }
            if filter != nil, drawn.isEmpty, !searches {
                Text("No match for “\(query)”")
                    .font(theme.ui)
                    .foregroundStyle(theme.muted)
                    .padding(.horizontal, inset)
                    .padding(.vertical, theme.spacing.s)
            }
            capped(rowStack)
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .keyMonitor(active: focused, handle: handle)
            .reportsFocus(.list, focused, slot: sidebarSlot)
        }
        .onChange(of: current, initial: true) { _, value in
            guard value != selected else { return }
            selected = value
            if let value { scroll?.scrollTo(value, anchor: .center) }
        }
        .onFocusPending(router, initial: true) {
            if picking, sidebarSlot == nil, let id = node.id, router?.pending?.node != nil, router?.take(dispatch.slot, node: id) == true {
                if filter != nil { scroll?.scrollTo(filterAnchor) }
                if searches { filterFocused = true } else { focused = true }
                return
            }
            guard let routedSlot, router?.take(routedSlot) == true else { return }
            if starting { cursor = selected ?? rows.first?.id }
            focused = true
        }
    }

    @ViewBuilder private var rowsBody: some View {
        // A static sidebar list has no query, creation cursor or popover to track.
        if sidebarSlot != nil, node.pickLocal, !picking, filter == nil, create == nil, popover == nil, node.string("query") == nil, !starting {
            selectableRows
        } else {
            selectableRows
                .onChange(of: node.string("focus"), initial: true) { _, value in
                    if let value { cursor = value }
                }
                .onChange(of: node.string("query"), initial: true) { _, value in
                    if let value, !searches || !filterFocused { query = value }
                }
                .onChange(of: cursor, initial: true) { report() }
                .onChange(of: query) { report() }
                .onChange(of: query) { clampCursor() }
                .onChange(of: rows.map(\.id)) { clampCursor() }
                .task(id: popover == nil) {
                    if picking, popover != nil { focused = true }
                }
                .onChange(of: focused) { _, on in
                    if picking { popover?.listFocused = on }
                }
        }
    }

    @ViewBuilder
    private func capped(_ content: some View) -> some View {
        if let scrollCap {
            ScrollView {
                content
            }
            .frame(height: scrollCap)
            .clipped()
        } else {
            content
        }
    }

    private func report() {
        guard picking, let popover else { return }
        popover.cursor = cursor
        popover.query = query
        popover.footer = rows.first { $0.id == cursor }?.footer
    }

    private func listRow(_ item: SDUIItem, leadWidth: CGFloat?, ruled: Bool) -> some View {
        let current: Bool = picking ? item.id == cursor : item.id == selected || item.id == marked
        let outlined = starting && focused && item.id == cursor
        let takes = picking && active && item.id == cursor && !item.disabled
        let press = {
            guard !pageCursor else {
                keysRefocus?.take()
                if !item.disabled { dispatch(node, .select(item.id)) }
                return
            }
            if !searches { focused = true }
            cursor = item.id
            select(item.id)
        }
        return Group {
            if people {
                PersonRow(item: item, ruled: ruled, selected: current, active: active, cursor: outlined, chevrons: chevrons, action: press)
            } else if !item.cells.isEmpty {
                CellsRow(item: item, ruled: ruled, selected: current, active: active, cursor: outlined, takes: takes, action: press)
            } else if item.isEvent {
                EventRow(item: item, leadWidth: leadWidth, selected: current, active: active, cursor: outlined, takes: takes, action: press)
            } else if sheetRow, let preview = item.preview {
                PreviewRow(item: item, preview: preview, cursor: outlined || takes, action: press)
            } else {
                ItemRow(item: item, selected: current, active: active, cursor: outlined, muted: item.disabled, faint: item.faint, tone: item.tone, detailHidden: sheetRow, help: item.help, iconWidth: pageCursor ? theme.iconColumn - theme.spacing.m : 14, takes: takes, badgeTone: item.tone, wrap: node.id == "people" || SDUITreeMore.key(item.id) != nil ? .free : RowWrap(), action: press) {
                    EmptyView()
                }
            }
        }
        .modifier(SheetRow(drawn: sheetRow && !item.isEvent, detail: item.detail, opens: item.icon?.hasPrefix("chevron") != true && !item.disabled))
        .itemMenu(item.menu) { dispatch.choose($0, item: item.id, in: node) }
        .id(item.id)
    }

    private func filterField(_ filter: SDUIListFilter) -> some View {
        HStack(spacing: theme.spacing.m) {
            Image(systemName: "magnifyingglass")
                .foregroundStyle(theme.muted)
            TextField("", text: $query)
                .fieldHint(filter.placeholder, shown: query.isEmpty)
                .textFieldStyle(.plain)
                .focused($filterFocused)
                .onSubmit {
                    guard let first = rows.first else { return }
                    cursor = first.id
                    select(first.id)
                }
                .keyMonitor(active: searches && filterFocused, handle: searchKey)
                .onChange(of: query) { _, text in ask(text) }
                .onKeyPress(.downArrow) {
                    focused = true
                    return .handled
                }
                .onKeyPress(.escape) {
                    guard query.isEmpty else {
                        query = ""
                        return .handled
                    }
                    guard formList else { return .ignored }
                    focused = true
                    return .handled
                }
            if !query.isEmpty, !searches {
                Text("\(rows.count) of \(items.filter { !$0.section }.count)")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .monospacedDigit()
            }
        }
        .font(theme.ui)
        .foregroundStyle(theme.foreground)
        .padding(.horizontal, theme.spacing.m)
        .frame(height: theme.control)
        .fieldChrome(focused: filterFocused, error: nil, dashed: false)
        .padding(.horizontal, theme.gutter)
        .padding(.vertical, theme.spacing.s)
    }

    private func ask(_ text: String) {
        guard let action = filter?.action, text != node.string("query") ?? "" || search != nil else { return }
        search?.cancel()
        search = Task { @MainActor in
            try? await Task.sleep(for: TextFieldNodeView.liveDelay)
            guard !Task.isCancelled else { return }
            search = nil
            dispatch(node, .named(action, .string(text)))
        }
    }

    private func searchKey(_ event: NSEvent) -> Bool {
        let input = event.window?.firstResponder as? NSTextInputClient
        guard event.modifierFlags.intersection([.command, .control, .option]).isEmpty, input?.hasMarkedText() != true else { return false }
        switch TreeKeys.action(keyCode: event.keyCode, control: false, command: false, side: side, shift: false, option: false) {
        case .move where event.specialKey != nil, .open:
            return handle(event)
        case .escape:
            event.window?.makeFirstResponder(nil)
            return keysHandle?(event) ?? false
        default:
            return false
        }
    }

    private func clampCursor() {
        guard picking, !rows.contains(where: { $0.id == cursor }) else { return }
        cursor = rows.contains(where: { $0.id == node.string("focus") }) ? node.string("focus") : searches ? rows.first { !$0.disabled }?.id : rows.first?.id
    }

    private func select(_ id: String, step: Bool = false) {
        if let item = rows.first(where: { $0.id == id }), item.disabled { return }
        if id == SDUIPopover.createCursor, let create {
            dispatch(node, .named(create.action, .object(["text": .string(query)])))
        } else {
            let activity = rows.first { $0.id == id }?.activity
            selected = id
            if !picksLocally(activity) { dispatch(node, .select(id)) }
            if !picking, popover == nil { rowPicked?(id, activity, step: step) }
        }
        if popover?.held != true { popover?.dismiss() }
    }

    private func handle(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags
        if filter != nil, event.charactersIgnoringModifiers == "/", flags.intersection([.command, .control, .option]).isEmpty {
            filterFocused = true
            return true
        }
        switch TreeKeys.action(keyCode: event.keyCode, control: flags.contains(.control), command: flags.contains(.command), side: side, shift: flags.contains(.shift), option: flags.contains(.option)) {
        case .move(let delta):
            // A step picks the row, and a disabled one takes no pick: the cursor would stay before it.
            let steps = picking || starting ? rows : rows.filter { !$0.disabled }
            let ids = steps.map { TreeRow(id: $0.id, depth: 0, parent: nil, hasChildren: false, expanded: false) }
            guard let id = TreeCursor.move(picking || starting ? cursor ?? selected : selected, by: delta, in: ids) else { return true }
            if picking || starting {
                cursor = id
            } else if id != selected {
                select(id, step: true)
            }
            scroll?.scrollTo(id)
        case .open where picking || starting:
            guard let cursor else { return true }
            select(cursor)
        case .escape where formList && keysHandle?(event) == true:
            break
        case .open, .focusMain, .escape:
            router?.requestMain(from: routedSlot ?? dispatch.slot)
        default:
            return keysHandle?(event) ?? false
        }
        return true
    }
}

struct SectionRow: View {
    let item: SDUIItem
    let first: Bool

    @Environment(\.theme) private var theme
    @Environment(\.rowText) private var inset

    @ViewBuilder var body: some View {
        if !item.cells.isEmpty {
            CellColumns {
                ForEach(Array(([item.grid?.label ?? item.label] + item.cells.map(\.text)).enumerated()), id: \.offset) { _, text in
                    Text(text).lineLimit(1)
                }
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.horizontal, inset)
            .padding(.vertical, theme.spacing.m)
            .overlay(alignment: .bottom) { theme.border.frame(height: 1).padding(.horizontal, inset) }
            .accessibilityAddTraits(.isHeader)
        } else if item.strong {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                Text(item.label)
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                    .fixedSize(horizontal: false, vertical: true)
                if let detail = item.detail {
                    Text(detail)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                        .layoutPriority(1)
                }
            }
            .padding(.horizontal, inset)
            .padding(.top, first ? 0 : theme.spacing.xl)
            .padding(.bottom, theme.spacing.s)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityAddTraits(.isHeader)
        } else {
            label
        }
    }

    private var label: some View {
        HStack(spacing: theme.spacing.m) {
            Text(item.label)
                .lineLimit(1)
            Spacer(minLength: theme.spacing.m)
            if let detail = item.detail {
                Text(detail)
                    .monospacedDigit()
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.tone(item.tone) ?? theme.muted)
        .padding(.horizontal, inset)
        .padding(.top, first ? 0 : theme.spacing.m)
        .frame(height: theme.rowHeight + (first ? 0 : theme.spacing.m), alignment: .bottomLeading)
        .accessibilityAddTraits(.isHeader)
    }
}

struct TreeNodeView: View {
    let node: SDUINode
    // Selection, layout and key handling use the same immutable tree.
    private let items: [SDUITreeItem]
    private let dock: [SDUITreeDock]

    init(node: SDUINode) {
        self.node = node
        items = node.treeItems()
        dock = node.treeDock()
    }

    @State private var selected: String?
    @State private var cursor: String?
    @State private var activated: String?
    @State private var awaited: String?
    @State private var origin: String?
    @State private var leader = false
    @State private var ownScroll: ScrollViewProxy?
    @State private var menuAnchor = RowMenuAnchor()
    @State private var width: CGFloat = 0
    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.focusRouter) private var router
    @Environment(\.sidebarSide) private var side
    @Environment(\.sidebarSlot) private var sidebarSlot
    @Environment(\.rowText) private var inset
    @Environment(\.sidebarRowPicked) private var rowPicked
    @Environment(\.sidebarHasField) private var sidebarHasField
    @Environment(\.sidebarTabs) private var sidebarTabs
    @Environment(\.treeHold) private var treeHold
    @Environment(\.rowNumbers) private var rowNumbers
    @Environment(\.paneFocus) private var panes
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.keysRefocus) private var keysRefocus

    private static let stickyLimit = 4

    private struct Row: Identifiable {
        let item: SDUITreeItem
        let depth: Int
        let section: Bool
        let first: Bool
        var block: SDUITreeBlock?
        var list: ListPlace?

        var id: String { item.id }
    }

    private enum ListPlace {
        case row, open, openTitled
    }

    @Environment(\.agentsFocus) private var agentsFocus
    @Environment(\.chatScreen) private var screen

    private var grouped: Bool { screen?.model.behaves.layout == .sessions }

    private struct Columns {
        let chevron: Bool
        let icon: Bool
    }

    private var rows: [Row] {
        var rows: [Row] = []
        func visit(_ items: [SDUITreeItem], _ depth: Int, _ block: SDUITreeBlock?) {
            for item in items {
                let section = depth == 0 && item.heading
                let block = section ? item.block : block
                rows.append(Row(item: item, depth: depth, section: section, first: rows.isEmpty, block: block, list: item.opensList ? .row : nil))
                visit(item.shownChildren, section ? depth : depth + 1, block)
            }
        }
        if let list = TreeCursor.openList(items) {
            rows.append(Row(item: list, depth: 0, section: false, first: true, list: list.shownChildren.first?.heading == true ? .open : .openTitled))
            visit(list.shownChildren, 0, nil)
        } else {
            visit(items, 0, nil)
        }
        return rows
    }

    private var current: String? {
        // Open items keeps the queue on screen while the sidebar follows its cursor.
        if node.id == "sessions", let screen, let page = rowPicked?.page.flatMap(PageAddress.route(of:)), screen.client.routes.behaviour(of: page.route).answers != nil { return node.string("selected") }
        if node.id == "sessions", let card = rowPicked?.page.flatMap(PageAddress.route(of:)).flatMap(DecisionEntry.card(of:)) { return DecisionEntry.row(of: card) }
        return node.pickLocal ? rowPicked?.shown(in: items.flatMap(\.visibleItems)) : node.string("selected")
    }

    private var scroller: ScrollViewProxy? { scroll ?? ownScroll }

    private var active: Bool { node.pageKeys ? keysFocused : focused }

    var body: some View {
        if node.pageKeys {
            paged(stack)
        } else if dock.isEmpty {
            keyed(stack)
        } else {
            keyed(VStack(spacing: 0) {
                ScrollViewReader { proxy in
                    ScrollView {
                        stack
                            .frame(maxWidth: .infinity, alignment: .topLeading)
                            .onAppear { ownScroll = proxy }
                    }
                    .clipped()
                    .environment(\.scrollProxy, proxy)
                }
                .overlay(alignment: .bottom) { TreeDockFade() }
                TreeDockView(dock: dock, selected: selected, cursor: focused ? cursor : nil, active: focused) { id in
                    cursor = id
                    focused = true
                    toggleDock(id)
                } add: { section in
                    if let add = section.add { dispatch(node, .named(add.action, .string(section.id))) }
                } open: { id in
                    cursor = id
                    focused = true
                    select(id)
                } choose: { row, entry in
                    dispatch.choose(entry, item: row.target, in: node)
                }
            })
        }
    }

    private func toggleDock(_ id: String) {
        guard let section = dock.first(where: { $0.id == id }) else { return }
        dispatch(node, section.expanded ? .collapse(id) : .expand(id))
    }

    private var stack: some View {
        let rows = rows
        let columns = Columns(
            chevron: rows.contains { !$0.section && $0.depth == 0 && $0.item.hasChildren },
            icon: rows.contains { !$0.section && $0.item.item.icon?.isEmpty == false }
        )
        let primary = TreeSelection.primary(rows.map { TreeSelection.Row(id: $0.id, target: $0.item.target, mirror: $0.item.mirrorOf != nil) }, selected: selected, origin: origin)
        let blocked = Array(rows.prefix { $0.block != nil })
        let measured = grouped || rows.contains { $0.item.lines > 1 || $0.item.wraps || $0.item.keep != nil || SDUITreeMore.key($0.id) != nil }
        // A scrolled lazy stack can leave its last row offscreen when the
        // pinned copy disappears. Lay out a lone row at its actual height.
        return Group {
            if rows.count == 1, let row = rows.first, blocked.isEmpty {
                treeRow(row, columns: columns, primary: primary)
            } else {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if !blocked.isEmpty {
                        TreeBlockFrame(sections: TreeBlockFrame.sections(blocked.map { ($0.id, $0.section, $0.block) })) { id in
                            if let row = blocked.first(where: { $0.id == id }) {
                                treeRow(row, columns: Columns(chevron: false, icon: columns.icon), primary: primary)
                            }
                        }
                    }
                    ForEach(rows.dropFirst(blocked.count)) { row in
                        treeRow(row, columns: columns, primary: primary)
                    }
                }
            }
        }
        .disclosureAnimation(Set(rows.filter(\.item.expanded).map(\.id)))
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .overlay(alignment: .top) {
            if scroller != nil, !node.pageKeys {
                let tree = TreeCursor.rows(items)
                StickyHeaders(rows: tree, limit: Self.stickyLimit, heights: measured ? rows.map { height($0, columns: columns) } : nil, pinned: measured ? rows.map { pinnedHeight($0, columns: columns) } : []) { id in
                    if let found = rows.first(where: { $0.id == id }) {
                        let row = Row(item: found.item, depth: found.depth, section: found.section, first: true, list: found.list == nil ? nil : .open)
                        itemRow(row, columns: columns, selected: false, cursor: false) {
                            if let target = TreeCursor.stickyTarget(id, in: tree, limit: Self.stickyLimit) {
                                scroller?.scrollTo(target, anchor: .top)
                            }
                        }
                    }
                }
            }
        }
    }

    private func labelLines(_ row: Row) -> Int {
        guard row.item.lines > 1, width > 0 else { return 1 }
        let badges = row.item.badges.reduce(CGFloat.zero) { $0 + TextLines.width($1.text, font: theme.nsFont(size: theme.typeSize - 1, bold: false)) + theme.spacing.xl }
        let taken = inset * 2 + CGFloat(row.depth) * theme.indent + (row.depth > 0 || row.item.hasChildren ? theme.indent + theme.spacing.m : 0) + (badges > 0 ? badges + theme.gutter + theme.spacing.m * 2 : 0)
        return TextLines.count(row.item.item.label, font: theme.nsFont(size: theme.typeSize, bold: false), width: width - taken, limit: row.item.lines)
    }

    private func rowWrap(_ row: Row, columns: Columns) -> RowWrap {
        let item = row.item
        guard item.wraps || item.keep != nil || SDUITreeMore.key(row.id) != nil, !row.section, row.list == nil, width > 0 else { return RowWrap() }
        let font = theme.nsFont(size: theme.typeSize, bold: false)
        let small = theme.nsFont(size: theme.typeSize - 1, bold: false)
        let slot = 14 + theme.spacing.m
        var taken = inset * 2 + CGFloat(row.depth) * theme.indent
        if grouped ? item.foldable : columns.chevron || row.depth > 0 || item.hasChildren { taken += theme.indent + theme.spacing.m }
        if item.keep == nil, !(item.item.icon ?? "").isEmpty || item.item.avatar != nil || columns.icon && !grouped { taken += slot }
        if item.labelIcon != nil { taken += slot }
        if item.mark != nil { taken += slot }
        if item.item.dot != nil { taken += 6 + theme.spacing.m }
        if let badge = item.item.badge { taken += TextLines.width(badge, font: small) + theme.spacing.xl }
        let badges = item.badges.reduce(CGFloat.zero) { $0 + TextLines.width($1.text, font: small) + theme.spacing.xl }
        if badges > 0 { taken += badges + theme.gutter + theme.spacing.m * 2 }
        let room = width - taken
        if let keep = item.keep, let second = item.second {
            let narrow = RowTitles.narrow(keep) { TextLines.width($0, font: small) <= room }
            return RowWrap(under: TextLines.count(narrow, font: small, width: room, limit: 3), second: narrow + second.dropFirst(keep.count))
        }
        guard item.keep == nil else { return RowWrap() }
        let titles = RowTitles.of(id: row.id, label: item.item.label)
        let title = titles.first { $0.split(separator: "\n").allSatisfy { TextLines.width(String($0), font: font) <= room } } ?? titles.last ?? item.item.label
        return RowWrap(label: TextLines.count(title, font: font, width: room, limit: 4), under: item.item.caption.map { TextLines.count(RowTitles.caption(id: row.id, $0), font: small, width: room, limit: 4) } ?? 1, title: title)
    }

    private func pinnedHeight(_ row: Row, columns: Columns) -> Double {
        if row.section || row.list != nil { return theme.rowHeight }
        if row.item.thin { return theme.rowHeightThin }
        return theme.rowHeight(lines: labelLines(row), under: row.item.second != nil || row.item.item.caption != nil || row.item.lines > 1 && row.item.item.detail != nil) + rowWrap(row, columns: columns).extra(theme)
    }

    private func height(_ row: Row, columns: Columns) -> Double {
        switch row.list {
        case .openTitled: theme.rowHeight * 2 + theme.spacing.m
        default: pinnedHeight(row, columns: columns) + (row.section && !row.first ? theme.spacing.m : 0)
        }
    }

    private func treeRow(_ row: Row, columns: Columns, primary: String?) -> some View {
        itemRow(row, columns: columns, selected: row.item.target == selected, soft: row.id != primary, inside: row.id == node.string("selectedIn"), cursor: node.pageKeys ? row.section && keysFocused && row.id == selected : focused && row.id == cursor) {
            arrive(at: row.id)
            switch row.item.tap {
            case .fold(let expand): dispatch(node, expand ? .expand(row.id) : .collapse(row.id))
            case .none: break
            default: select(row.id)
            }
        }
        .id(row.id)
    }

    private func arrive(at id: String) {
        guard !node.pageKeys else {
            keysRefocus?.take()
            return
        }
        cursor = id
        focused = true
    }

    private func paged(_ content: some View) -> some View {
        content
            .onChange(of: current, initial: true) { _, value in
                selected = value
                if let value { scroller?.scrollTo(rowID(value)) }
            }
    }

    private func keyed(_ content: some View) -> some View {
        content
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .keyMonitor(active: focused, handle: handle)
        .reportsFocus(.tree(field: sidebarHasField), focused, slot: sidebarSlot)
        .onChange(of: focused) { _, focused in
            if !focused { leader = false }
            if focused { treeHold?.land() }
        }
        .onChange(of: rowNumbers.lands) {
            treeHold?.land()
        }
        .onChange(of: current, initial: true) { _, value in
            guard value != selected else { return }
            selected = value
            awaited = value.flatMap { id in rows.contains { $0.item.target == id } ? nil : id }
            if let value { scroller?.scrollTo(rowID(value), anchor: .center) }
        }
        .onFocusPending(router, initial: true) {
            guard let sidebarSlot else { return }
            let wanted = router?.pending?.node.flatMap { id in rows.first { $0.id == id }?.id }
            guard router?.take(sidebarSlot, node: wanted) == true else { return }
            cursor = wanted ?? selected.map(rowID) ?? rows.first?.id
            if let wanted { scroller?.scrollTo(wanted) }
            focused = true
        }
        .onChange(of: TreeCursor.rows(items, dock: dock).map(\.id)) { old, new in
            defer { activated = nil }
            if let awaited, rows.contains(where: { $0.item.target == awaited }) {
                self.awaited = nil
                scroller?.scrollTo(rowID(awaited), anchor: .center)
                return
            }
            if let list = rows.first(where: { $0.item.opensList && $0.id == cursor }), old.contains(list.id), new.contains(list.id) {
                scroller?.scrollTo(list.id, anchor: list.item.expanded ? .top : nil)
                return
            }
            if grouped, let cursor, !new.contains(cursor), old.first != new.first {
                self.cursor = selected.map(rowID).flatMap { new.contains($0) ? $0 : nil } ?? new.first
                return
            }
            guard let id = TreeCursor.settle(cursor, activated: cursor == activated, from: old, to: new) else { return }
            cursor = id
            scroller?.scrollTo(id)
        }
    }

    @ViewBuilder
    private func itemRow(_ row: Row, columns: Columns, selected: Bool, soft: Bool = false, inside: Bool = false, cursor: Bool, action: @escaping () -> Void) -> some View {
        if row.section {
            SectionLabel(item: row.item, spaced: !row.first, cursor: cursor, leads: row.item.foldable && (grouped || row.item.runs)) {
                arrive(at: row.id)
                rowPicked?(row.id, row.item.item.activity)
            } fold: {
                arrive(at: row.id)
                if row.item.foldable { dispatch(node, row.item.expanded ? .collapse(row.id) : .expand(row.id)) }
            }
        } else if row.list == .open || row.list == .openTitled {
            ListBack(item: row.item, titled: row.list == .openTitled, cursor: cursor, action: action)
        } else {
            let digit = leader || rowNumbers.shown ? row.item.number.map(String.init) : nil
            ItemRow(item: row.item.item, selected: selected, active: active, soft: soft, cursor: cursor, muted: row.item.muted, faint: row.item.faint, tone: row.item.macTone, detailTone: row.item.detailTone, detailFaint: row.item.detailFaint, detailHidden: digit != nil, depth: row.depth, badges: row.item.badges, changes: row.item.changes, labelIcon: row.item.labelIcon, mark: row.item.mark, trail: row.item.trail, help: row.item.help, offer: row.item.offer, waits: row.item.expanded ? nil : row.item.waits, inside: inside, thin: row.item.thin, second: row.item.second, lines: row.item.lines > 1 ? labelLines(row) : nil, plain: grouped, fold: grouped && row.item.foldable ? row.item.expanded : nil, foldTap: { dispatch(node, row.item.expanded ? .collapse(row.id) : .expand(row.id)) }, menuAnchor: cursor ? menuAnchor : nil, reserveIcon: columns.icon && !grouped, keyCap: digit, wordEms: TreeWords.ems, wrap: rowWrap(row, columns: columns), edge: row.item.edge, spoken: row.item.spoken, action: action) {
                if !grouped {
                    Disclosure(hasChildren: row.item.foldable, expanded: row.item.expanded, reserve: columns.chevron) { expanded in
                        dispatch(node, expanded ? .collapse(row.id) : .expand(row.id))
                    }
                }
            }
            .itemMenu(node.rowMenu(row.item)) { dispatch.choose($0, item: row.item.target, in: node) }
            .modifier(RowAdd(add: row.item.add, cursor: cursor, folds: grouped && row.item.foldable) {
                if let add = row.item.add { dispatch(node, .named(add.action, .string(row.id))) }
            })
        }
    }

    private func rowID(_ selected: String) -> String {
        let rows = rows
        if rows.contains(where: { $0.id == selected }) { return selected }
        if let copy = rows.first(where: { $0.item.target == selected }) { return copy.id }
        return rows.first(where: { $0.id == node.string("selectedIn") })?.id ?? selected
    }

    private func pick(_ target: String, activity: String?, action: Bool = false) {
        if !(node.pickLocal && rowPicked != nil && activity != nil) { dispatch(node, .select(target)) }
        if !action || activity != nil { rowPicked?(target, activity) }
    }

    private func select(_ id: String) {
        if let page = dock.first(where: { $0.id == id }), let open = page.open {
            selected = open
            origin = id
            pick(open, activity: page.activity)
            return
        }
        let item = rows.first(where: { $0.id == id })?.item ?? dock.flatMap(\.rows).first(where: { $0.id == id })
        let target = item?.target ?? id
        if let item, item.runs {
            rowPicked?(id, item.item.activity)
            return
        }
        guard !node.pageKeys else {
            dispatch(node, .select(target))
            return
        }
        if item?.action != true { selected = target; origin = id } else if item?.hasChildren == false { activated = id }
        pick(target, activity: item?.item.activity, action: item?.action == true)
        if let item, case .open(_, unfold: true) = item.tap { dispatch(node, .expand(id)) }
    }

    private func handle(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags
        let plain = flags.intersection([.command, .control, .option, .shift]).isEmpty
        if leader {
            leader = false
            let sessions = grouped
            guard !TreeChord.passes(command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift), sessions: sessions) else { return false }
            chord(TreeChord.resolve(event.keyCode, shift: flags.contains(.shift), sessions: sessions))
            return true
        }
        if plain, event.keyCode == TreeChord.leader {
            leader = true
            return true
        }
        if grouped, let panes, flags.intersection([.command, .control, .option]).isEmpty, event.charactersIgnoringModifiers == "?" {
            panes.keysShown.toggle()
            return true
        }
        if sidebarHasField, flags.intersection([.command, .control, .option]).isEmpty, event.charactersIgnoringModifiers == SidebarField.key {
            chord(.focusField)
            return true
        }
        if plain, let key = event.charactersIgnoringModifiers, menuKey(key) { return true }
        if plain, event.charactersIgnoringModifiers == RowMenu.key, openRowMenu() { return true }
        if grouped, AgentsChord.control(keyCode: event.keyCode, command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift)) { return false }
        let rows = TreeCursor.rows(items, dock: dock)
        guard let action = TreeKeys.action(keyCode: event.keyCode, control: flags.contains(.control), command: flags.contains(.command), side: side, shift: flags.contains(.shift), option: flags.contains(.option)) else { return false }
        let command = TreeCursor.resolve(action, cursor: cursor, in: rows)
        if action == .escape, command == .focusMain, grouped { return false }
        switch command {
        case .cursor(let id):
            if !dock.contains(where: { $0.id == id }), !dock.flatMap(\.rows).contains(where: { $0.id == id }), let target = TreeCursor.scrollTarget(id, from: cursor, in: rows, limit: Self.stickyLimit) { scroller?.scrollTo(target) }
            cursor = id
        case .select(let id): select(id)
        case .openPage(let id):
            select(id)
            router?.requestMain(from: sidebarSlot ?? dispatch.slot)
        case .remove(let id):
            let item = treeItem(id)
            guard let item, let entry = node.rowMenu(item).first(where: { $0.key == Self.removeKey }) else { return false }
            dispatch.choose(entry, item: item.target, in: node)
        case .expand(let id): dispatch(node, .expand(id))
        case .collapse(let id):
            if rows.contains(where: { $0.list && $0.id == id }) { cursor = id }
            dispatch(node, .collapse(id))
        case .focusMain: router?.requestMain(from: sidebarSlot ?? dispatch.slot)
        case .cycleTabs(let delta): cycleTabs(by: delta)
        case nil: break
        }
        return true
    }

    private static let removeKey = "cmd+delete"

    private func treeItem(_ id: String) -> SDUITreeItem? {
        rows.first(where: { $0.id == id })?.item ?? dock.flatMap(\.rows).first(where: { $0.id == id })
    }

    private func menuKey(_ key: String) -> Bool {
        guard let id = cursor ?? selected, let row = rows.first(where: { $0.id == id }), let entry = node.rowMenu(row.item).first(where: { $0.key == key && !$0.disabled }) else { return false }
        dispatch.choose(entry, item: row.item.target, in: node)
        return true
    }

    private func openRowMenu() -> Bool {
        guard let id = cursor, let row = rows.first(where: { $0.id == id }), case let entries = node.rowMenu(row.item), !entries.isEmpty else { return false }
        RowMenu.popUp(entries, at: menuAnchor.view, theme: theme, slot: dispatch.slot) { dispatch.choose($0, item: row.item.target, in: node) }
        return true
    }

    private func cycleTabs(by delta: Int) {
        guard let tabs = sidebarTabs, let next = TabCycle.next(tabs.items().map(\.id), from: tabs.string("selected"), by: delta) else { return }
        dispatch(tabs, .select(next))
    }

    private func chord(_ chord: TreeChord?) {
        switch chord {
        case .focusField:
            guard let sidebarSlot, sidebarHasField else { return }
            router?.request(sidebarSlot + SidebarField.suffix)
        case .jump, .needs, .last:
            if let chord { agentsFocus?.go(chord, from: .main) }
        case .composer: router?.requestMain(from: sidebarSlot ?? dispatch.slot)
        case .tree, nil: break
        }
    }
}

private struct RowAdd: ViewModifier {
    let add: SDUITreeDock.Add?
    let cursor: Bool
    let folds: Bool
    let fire: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.rowText) private var inset

    func body(content: Content) -> some View {
        if let add {
            content
                .overlay(alignment: .trailing) {
                    if hovering || cursor {
                        Button(action: fire) {
                            Image(systemName: add.icon.map { SymbolName.resolve($0) } ?? "plus")
                                .font(theme.uiSmall)
                                .foregroundStyle(add.icon == nil ? theme.text2 : theme.muted)
                                .frame(width: theme.rowHeight, height: theme.rowHeight)
                                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.surface2))
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .help(add.help ?? add.label)
                        .accessibilityLabel(add.label)
                        .padding(.trailing, inset - theme.spacing.s + (folds ? theme.rowHeight : 0))
                    }
                }
                .onHover { hovering = $0 }
        } else {
            content
        }
    }
}

private struct ListBack: View {
    let item: SDUITreeItem
    let titled: Bool
    let cursor: Bool
    let action: () -> Void

    static let label = "All sessions"

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.rowText) private var inset

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: "chevron.left")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .frame(width: 14)
                Text(Self.label)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                Spacer(minLength: 0)
            }
            .font(theme.ui)
            .padding(.horizontal, inset)
            .frame(height: theme.rowHeight)
            .modifier(RowChrome(selected: false, active: false, cursor: cursor, hovering: $hovering, action: action))
            .help("Back to all sessions (Esc)")
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isButton)
            .testRow(item.id, label: Self.label, selected: false, focused: cursor, hovered: hovering)
            if titled {
                HStack(spacing: theme.spacing.m) {
                    Text(item.item.label)
                        .lineLimit(1)
                    Spacer(minLength: theme.spacing.m)
                    Text((item.count ?? 0).formatted(.number.locale(Locale(identifier: "en_US"))))
                        .monospacedDigit()
                }
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .padding(.horizontal, inset)
                .padding(.top, theme.spacing.m)
                .frame(height: theme.rowHeight + theme.spacing.m)
                .accessibilityElement(children: .combine)
                .accessibilityAddTraits(.isHeader)
            }
        }
    }
}

private struct SectionLabel: View {
    let item: SDUITreeItem
    let spaced: Bool
    let cursor: Bool
    let leads: Bool
    let open: () -> Void
    let fold: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.rowText) private var inset

    private var tap: () -> Void { item.runs && !item.foldable ? open : fold }

    var body: some View {
        HStack(spacing: leads ? theme.spacing.m : theme.spacing.s) {
            if leads {
                DisclosureChevron(expanded: item.expanded, font: .system(size: 8, weight: .semibold))
                    .frame(width: theme.indent)
            }
            Text(item.item.label)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(item.help ?? item.item.label)
            if !item.expanded, !leads {
                Image(systemName: "chevron.right")
                    .font(.system(size: 8, weight: .semibold))
            }
            Spacer(minLength: theme.spacing.m)
            if let detail = item.item.detail {
                Text(detail)
                    .monospacedDigit()
                    .foregroundStyle(theme.tone(item.detailTone) ?? theme.muted)
                    .lineLimit(1)
                    .fixedSize()
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(hovering ? theme.text2 : theme.muted)
        .padding(.leading, leads ? inset - theme.spacing.s : inset)
        .padding(.trailing, inset)
        .frame(height: theme.rowHeight)
        .rowHighlight(hovering && (item.foldable || item.runs) ? theme.hover : .clear, ring: cursor ? theme.accent : nil)
        .padding(.top, spaced ? theme.spacing.m : 0)
        .contentShape(Rectangle())
        .onTapGesture(perform: tap)
        .onHover { hovering = $0 }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
        .accessibilityAction(named: item.expanded ? "Collapse" : "Expand", fold)
        .testRow(item.id, label: item.item.label, selected: false, focused: cursor, hovered: hovering)
    }
}

private struct StickyHeaders<Header: View>: View {
    let rows: [TreeRow]
    let limit: Int
    let heights: [Double]?
    let pinned: [Double]
    @ViewBuilder let header: (String) -> Header

    @State private var offset: CGFloat = 0
    @Environment(\.theme) private var theme
    @Environment(\.sidebarSlot) private var sidebarSlot
    @Environment(\.needsPassed) private var needsPassed

    private var passed: Bool {
        needsPassed != nil && heights.map { TreeCursor.passed(StatusLine.needsGroup, in: rows, offset: offset, heights: $0) } ?? false
    }

    var body: some View {
        Color.clear
            .onChange(of: passed, initial: true) { needsPassed?(passed) }
            .onDisappear { needsPassed?(false) }
            .onGeometryChange(for: CGFloat.self) { max(0, -$0.frame(in: .scrollView).minY) } action: { offset = $0 }
            .overlay(alignment: .top) {
                let ids = heights.map { TreeCursor.sticky(rows, offset: offset, heights: $0, pinned: pinned, limit: limit) } ?? TreeCursor.sticky(rows, top: Int(offset / theme.rowHeight), limit: limit)
                if !ids.isEmpty {
                    VStack(spacing: 0) {
                        ForEach(ids.indices, id: \.self) { header(ids[$0]) }
                    }
                    .background(sidebarSlot == nil ? theme.background : theme.surface1, ignoresSafeAreaEdges: [])
                    .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
                    .offset(y: offset)
                }
            }
    }
}

struct Disclosure: View {
    let hasChildren: Bool
    let expanded: Bool
    var reserve = true
    let toggle: (Bool) -> Void

    private static let cell: CGFloat = 20

    static func overhang(_ theme: Theme) -> CGFloat { (cell - theme.indent) / 2 }

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        if hasChildren {
            Button { toggle(expanded) } label: {
                DisclosureChevron(expanded: expanded, font: .system(size: 8, weight: .semibold))
                    .foregroundStyle(hovering ? theme.foreground : theme.muted)
                    .frame(width: Self.cell, height: Self.cell)
                    .background {
                        if hovering { RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.hover) }
                    }
                    .overlay {
                        if hovering { RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.borderStrong) }
                    }
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .onHover { hovering = $0 }
            .accessibilityLabel(expanded ? "Collapse" : "Expand")
            .frame(width: theme.indent, height: theme.rowHeight)
        } else if reserve {
            Color.clear.frame(width: theme.indent)
        }
    }
}

enum TreeWords {
    static let ems: CGFloat = 12
}

/// A row on the page of a card: taller, with a line under it and a chevron when a press opens a page.
/// The start of a text on a page. The row opens the whole text.
private struct PreviewRow: View {
    let item: SDUIItem
    let preview: String
    let cursor: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Text(preview)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .lineLimit(3)
                .truncationMode(.tail)
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, theme.spacing.s)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .rowHighlight(hovering ? theme.hover : .clear, ring: cursor ? theme.accent : nil)
        .onHover { hovering = $0 }
        .accessibilityLabel(item.label + ". " + preview)
        .testRow(item.id, label: item.label, selected: false, focused: cursor, hovered: hovering)
    }
}

private struct SheetRow: ViewModifier {
    let drawn: Bool
    let detail: String?
    let opens: Bool

    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        if drawn {
            HStack(spacing: theme.spacing.m) {
                content
                if let detail {
                    Text(detail)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(detail)
                }
                if opens {
                    Image(systemName: "chevron.right")
                        .font(theme.glyph)
                        .foregroundStyle(theme.faint)
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                }
            }
            .padding(.vertical, theme.spacing.m)
            .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
        } else {
            content
        }
    }
}

struct ItemRow<Leading: View>: View {
    let item: SDUIItem
    let selected: Bool
    var active = true
    var soft = false
    var cursor = false
    var muted = false
    var faint = false
    var tone: String?
    var detailTone: String?
    var detailFaint = false
    var detailHidden = false
    var depth = 0
    var badges: [SDUIHeaderBadge] = []
    var changes: SDUIChanges?
    var labelIcon: String?
    var mark: SDUITreeMark?
    var trail: String?
    var help: String?
    var offer: String?
    var waits: SDUITreeWaits?
    var inside = false
    var thin = false
    var second: String?
    var lines: Int?
    var plain = false
    var fold: Bool?
    var foldTap: () -> Void = {}
    var menuAnchor: RowMenuAnchor?
    var note: ItemNote?
    var reserveIcon = false
    var reserveTrailing: CGFloat = 0
    var iconWidth: CGFloat = 14
    var keyCap: String?
    var takes = false
    var badgeTone: String?
    var wordEms: CGFloat = 6
    var wrap = RowWrap()
    var edge: String?
    var spoken: String?
    let action: () -> Void
    @ViewBuilder let leading: () -> Leading

    @State private var hovering = false
    @State private var detailWidth = CGFloat.infinity
    @State private var detailIdeal = CGFloat.zero
    @Environment(\.theme) private var theme
    @Environment(\.rowText) private var inset

    var body: some View {
        row
            .testRow(item.id, label: item.label, selected: selected, focused: cursor || takes, hovered: hovering)
    }

    @ViewBuilder private var labelText: some View {
        let titles = RowTitles.of(id: item.id, label: item.label)
        if wrap.grows, titles.count > 1 {
            ViewThatFits(in: .horizontal) {
                ForEach(titles.dropLast(), id: \.self) { title in
                    Text(title).fixedSize()
                }
                Text(titles[titles.count - 1]).fixedSize(horizontal: false, vertical: true)
            }
            .accessibilityElement()
            .accessibilityLabel(spoken ?? item.label)
        } else {
            Text(wrap.title ?? item.label)
                .lineLimit(wrap.label > 1 ? wrap.label : lines ?? 1)
                .fixedSize(horizontal: false, vertical: wrap.grows)
                .accessibilityLabel(spoken ?? item.label)
        }
    }

    private var row: some View {
        HStack(spacing: theme.spacing.m) {
            leading()
            if second != nil || lines != nil {
                EmptyView()
            } else if thin {
                if !plain { Color.clear.frame(width: 14, height: 1) }
            } else if let avatar = item.avatar {
                AvatarView(avatar: avatar)
                    .frame(width: 14)
            } else if let icon = item.icon, !icon.isEmpty {
                let symbol = SymbolName.resolve(icon)
                if tone == "warning", symbol.hasSuffix(".fill") {
                    Image(systemName: symbol)
                        .symbolRenderingMode(.palette)
                        .foregroundStyle(theme.onWarning, theme.warning)
                        .frame(width: iconWidth)
                } else {
                    Image(systemName: symbol)
                        .foregroundStyle(theme.tone(tone) ?? theme.muted)
                        .frame(width: iconWidth)
                }
            } else if reserveIcon {
                Color.clear.frame(width: 14, height: 1)
            }
            if let labelIcon {
                Image(systemName: SymbolName.resolve(labelIcon))
                    .foregroundStyle(theme.muted)
                    .frame(width: 14)
            }
            if let mark {
                AgentTile(mark: mark)
                    .padding(.leading, theme.spacing.s - theme.spacing.m)
            }
            RowLayout(hasDetail: item.detail != nil && lines == nil && !detailHidden && !parted, lead: labelIcon == nil ? theme.gutter + theme.spacing.m * 2 : theme.spacing.l, spacing: theme.spacing.m, keptLabel: keptLabel, keptDetail: wrap.grows ? max(keptDetail, detailIdeal) : keptDetail, foldable: badges.map { ($0.tone ?? "").isEmpty }, grows: wrap.grows) {
                VStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: theme.spacing.s) {
                        labelText
                            .foregroundStyle(faint ? theme.faint : muted ? theme.muted : theme.foreground)
                            .truncationMode(Text.TruncationMode(item.truncate))
                            .help(help ?? item.label)
                            .layoutPriority(1)
                        if let trail {
                            Text(trail)
                                .font(theme.monoSmall)
                                .foregroundStyle(theme.faint)
                                .lineLimit(1)
                                .fixedSize()
                        }
                        if let note {
                            ItemNoteView(note: note)
                        }
                    }
                    if let second = under {
                        Text(wrap.second ?? second)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.tone(detailTone) ?? theme.muted)
                            .lineLimit(wrap.under)
                            .truncationMode(.tail)
                            .help(second)
                    } else if let caption = item.caption {
                        Text(RowTitles.caption(id: item.id, caption))
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                            .lineLimit(wrap.under)
                            .fixedSize(horizontal: false, vertical: wrap.grows)
                            .truncationMode(.tail)
                            .help(caption)
                    }
                }
                ForEach(Array(badges.enumerated()), id: \.offset) { _, badge in
                    ViewThatFits(in: .horizontal) {
                        BadgeLabel(text: badge.text, tone: theme.tone(badge.tone), outline: badge.outline)
                            .fixedSize()
                        Color.clear.frame(width: 0, height: 0)
                    }
                }
                if let waits {
                    RowWaits(waits: waits, total: item.detail)
                }
                if let detail = item.detail, !detailHidden, parted {
                    RowPartText(part: .total) {
                        Text(detail)
                            .font(theme.uiSmall)
                            .monospacedDigit()
                            .foregroundStyle(detailInk)
                            .lineLimit(1)
                            .frame(minWidth: theme.typeSize, alignment: .trailing)
                    }
                }
                if let detail = item.detail, lines == nil, !detailHidden, !parted {
                    Text(detail)
                        .font(theme.uiSmall)
                        .foregroundStyle(detailInk)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(detail)
                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .trailing)
                        .opacity(detailWidth + 0.5 < min(detailIdeal, keptDetail) ? 0 : 1)
                        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { detailWidth = $0 }
                        .background {
                            Text(detail)
                                .font(theme.uiSmall)
                                .fixedSize()
                                .hidden()
                                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { detailIdeal = $0 }
                        }
                }
            }
            .frame(maxWidth: .infinity)
            if thin, let icon = item.icon, !icon.isEmpty {
                Image(systemName: SymbolName.resolve(icon))
                    .font(.system(size: 8, weight: .semibold))
                    .foregroundStyle(theme.muted)
            }
            VoiceRowMark(rowID: item.id)
            if let offer {
                OfferRowMark(row: item.id, help: offer)
            }
            if let badge = item.badge {
                BadgeLabel(text: badge, tone: theme.tone(badgeTone) ?? theme.accentInk)
                    .fixedSize()
            }
            if let changes {
                ChangeCounts(changes: changes)
            }
            if let keyCap {
                Text(keyCap)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.accentInk)
                    .padding(theme.spacing.badge)
                    .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.accent))
                    .fixedSize()
            }
            if let ink = theme.tone(item.dot) {
                Circle()
                    .fill(ink)
                    .frame(width: 6, height: 6)
                    .help(item.dotHelp ?? "")
                    .testNode(item.id + ".dot", role: "dot")
            }
            if let fold {
                Disclosure(hasChildren: true, expanded: fold) { _ in foldTap() }
                    .padding(.trailing, Disclosure.overhang(theme) + theme.spacing.s - theme.spacing.m)
            }
        }
        .font(theme.ui)
        .padding(.leading, inset + CGFloat(depth) * theme.indent)
        .padding(.trailing, inset + reserveTrailing)
        .padding(.vertical, wrap.grows ? theme.spacing.xs : 0)
        .frame(minHeight: height, maxHeight: wrap.grows ? nil : height)
        .background(alignment: .leading) { if !plain { guides } }
        .background { if let menuAnchor { RowMenuAnchorView(anchor: menuAnchor) } }
        .modifier(RowChrome(selected: selected, active: active, cursor: cursor, soft: soft, inside: inside, edge: edge, hovering: $hovering, action: action))
    }

    private var under: String? { second ?? (lines == nil ? nil : item.detail) }

    private var height: CGFloat { thin ? theme.rowHeightThin : theme.rowHeight(lines: lines ?? 1, under: under != nil || item.caption != nil) + wrap.extra(theme) }

    private var parted: Bool { waits != nil }

    private var detailInk: Color {
        if detailFaint { return theme.faint }
        if detailTone == "plain" { return theme.text2 }
        return theme.tone(detailTone ?? tone) ?? theme.muted
    }

    private var keptDetail: CGFloat { theme.typeSize * wordEms }

    private var keptLabel: CGFloat { theme.typeSize * 10 }

    private var guides: some View {
        ForEach(0..<depth, id: \.self) { level in
            theme.border
                .frame(width: 1)
                .offset(x: inset + CGFloat(level) * theme.indent + theme.indent / 2)
        }
    }
}

private struct RowPartText<Content: View>: View {
    let part: RowPart
    @ViewBuilder let content: () -> Content

    var body: some View {
        ViewThatFits(in: .horizontal) {
            content()
                .fixedSize()
            Color.clear.frame(width: 0, height: 0)
        }
        .layoutValue(key: RowPartKey.self, value: part)
    }
}

private struct RowWaits: View {
    let waits: SDUITreeWaits
    let total: String?

    @Environment(\.theme) private var theme

    var body: some View {
        RowPartText(part: .words) {
            Text(waits.text)
                .font(theme.uiSmall)
                .foregroundStyle(theme.warningInk)
                .lineLimit(1)
                .help(help)
        }
        RowPartText(part: .short) {
            HStack(spacing: 2) {
                Image(systemName: "exclamationmark.circle")
                Text(String(waits.count))
                    .monospacedDigit()
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.warningInk)
            .help(help)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(waits.text)
        }
    }

    private var help: String {
        guard let total, !total.isEmpty else { return waits.text }
        return "\(waits.text) · \(total) in all"
    }
}

struct ItemNote: Equatable {
    let text: String
    let attention: Bool
}

private struct ItemNoteView: View {
    let note: ItemNote

    @Environment(\.theme) private var theme

    var body: some View {
        if note.attention {
            BadgeLabel(text: note.text, tone: theme.warningInk)
                .lineLimit(1)
                .fixedSize()
                .help(note.text)
        } else {
            Text("· " + note.text)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(note.text)
        }
    }
}

struct ChangeCounts: View {
    let changes: SDUIChanges

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.xs) {
            Text("+\(changes.added)").foregroundStyle(theme.successInk)
            Text("−\(changes.removed)").foregroundStyle(theme.dangerInk)
        }
        .font(theme.uiSmall)
        .monospacedDigit()
        .lineLimit(1)
        .fixedSize()
    }
}

extension View {
    func itemMenu(_ entries: [SDUIMenuEntry], choose: @escaping (SDUIMenuEntry) -> Void) -> some View {
        modifier(ItemMenu(entries: entries, choose: choose))
    }
}

private struct ItemMenu: ViewModifier {
    let entries: [SDUIMenuEntry]
    let choose: (SDUIMenuEntry) -> Void

    @Environment(\.sduiDispatch) private var dispatch

    func body(content: Content) -> some View {
        if entries.isEmpty {
            content
        } else {
            content.contextMenu { RowMenuItems(entries: entries, slot: dispatch.slot, choose: choose) }
        }
    }
}

extension ItemRow where Leading == EmptyView {
    init(item: SDUIItem, selected: Bool, active: Bool, tone: String? = nil, action: @escaping () -> Void) {
        self.init(item: item, selected: selected, active: active, tone: tone, action: action) { EmptyView() }
    }
}

struct AgentTile: View {
    let mark: SDUITreeMark
    var size: CGFloat = 14
    @Environment(\.theme) private var theme

    var body: some View {
        RoundedRectangle(cornerRadius: size * 0.25, style: .continuous)
            .fill(theme.surface3)
            .overlay(RoundedRectangle(cornerRadius: size * 0.25, style: .continuous).strokeBorder(theme.border, lineWidth: 0.5))
            .overlay {
                Text(mark.monogram)
                    .font(.system(size: size * 0.5, weight: .semibold, design: .rounded))
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .minimumScaleFactor(0.6)
            }
            .frame(width: size, height: size)
            .help(mark.label)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(mark.label)
    }
}
