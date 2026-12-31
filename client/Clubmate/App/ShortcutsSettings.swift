import AppKit
import SwiftUI

import ClubmateKit

struct ShortcutsSettings: View {
    let plugins: SettingsPlugins

    @State private var query = ""
    @State private var changedOnly = false
    @State private var byKey: ByKey?
    @State private var edit: KeyEdit?
    @State private var cursor: String?
    @State private var listWidth: CGFloat = 0
    @State private var widest: [String: ShortcutWidths] = [:]
    @FocusState private var searchFocused: Bool
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    private var overrides: ShortcutOverrides { .shared }

    var body: some View {
        VStack(spacing: 0) {
            SettingsPageHeader(title: SettingsPage.shortcuts.title) {
                if !changedEntries.isEmpty {
                    SettingsButton(label: "Reset all", kind: .ghost, last: true, action: resetAll)
                        .help(changedEntries.map(\.action).joined(separator: "\n"))
                        .testNode("shortcuts.reset-all", role: "button", label: "Reset all")
                }
            }
            toolbar
                .padding(.top, SettingsMetrics.page.top)
                .padding(.horizontal, SettingsMetrics.page.leading + SettingsMetrics.inset)
                .padding(.bottom, theme.spacing.l)
            ScrollViewReader { proxy in
                ScrollView {
                    list
                        .padding(.horizontal, SettingsMetrics.page.leading + SettingsMetrics.inset - theme.spacing.l)
                        .padding(.bottom, theme.spacing.xl)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(Rectangle())
                        .onTapGesture { edit = nil }
                }
                .clipped()
                .onChange(of: edit?.entry.id ?? cursor) { _, id in
                    if let id { withAnimation(nil) { proxy.scrollTo(id) } }
                }
                .onChange(of: landingEntry, initial: true) { _, id in
                    guard let id else { return }
                    query = ""
                    changedOnly = false
                    byKey = nil
                    edit = nil
                    cursor = id
                    navigator.landed()
                    Task { proxy.scrollTo(id, anchor: .center) }
                }
            }
            ShortcutsFooter()
        }
        .font(theme.ui)
        .background(theme.background.contentShape(Rectangle()).onTapGesture { edit = nil })
        .keyMonitor(active: true, handle: handle)
        .task { loadGhosttyBinds() }
        .onChange(of: changedEntries.isEmpty) { _, empty in if empty { changedOnly = false } }
        .onChange(of: edit != nil || byKey == .recording, initial: true) { _, on in overrides.recording = on }
        .onDisappear { overrides.recording = false }
        .onChange(of: navigator.shortcutsQuery, initial: true) { _, text in
            guard let text else { return }
            changedOnly = false
            byKey = nil
            query = text
            navigator.tookShortcutsQuery()
        }
    }

    private var landingEntry: String? {
        guard let landing = navigator.landing else { return nil }
        return allEntries.first { SettingsPage.shortcutAnchor($0.id) == landing }?.id
    }

    private var sections: [ShortcutSection] {
        ShortcutCatalog.sections(plugins: plugins.sorted)
    }

    private var allEntries: [ShortcutEntry] {
        sections.flatMap(\.entries)
    }

    private var changedEntries: [ShortcutEntry] {
        allEntries.filter(overrides.isChanged)
    }

    private var visible: [ShortcutSection] {
        let terms = query.lowercased().split(whereSeparator: \.isWhitespace).map(String.init)
        let keyed = byKey?.key.map { Set(overrides.using($0, in: allEntries).map(\.id)) }
        return sections.compactMap { section in
            let entries = section.entries.filter { entry in
                if changedOnly, !overrides.isChanged(entry) { return false }
                if let keyed, !keyed.contains(entry.id) { return false }
                let text = ([entry.action, entry.shown, entry.place, entry.detail] + overrides.keys(entry).map(ShortcutCatalog.label)).joined(separator: "\n").lowercased()
                return terms.allSatisfy(text.contains)
            }
            return entries.isEmpty ? nil : ShortcutSection(id: section.id, title: section.title, entries: entries, locked: section.locked)
        }
    }

    private var toolbar: some View {
        HStack(spacing: theme.spacing.l) {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(theme.muted)
                TextField("Search actions", text: $query)
                    .textFieldStyle(.plain)
                    .focused($searchFocused)
                    .onSubmit { searchFocused = false }
                if !searchFocused {
                    KeyCapLabel(label: "/")
                }
            }
            .padding(theme.spacing.field)
            .frame(height: theme.control)
            .fieldChrome(focused: searchFocused)
            .frame(minWidth: 0, maxWidth: .infinity)
            ByKeyButton(byKey: byKey) {
                edit = nil
                byKey = byKey == nil ? .recording : nil
            }
            if !changedEntries.isEmpty {
                ShortcutsFilter(changedOnly: $changedOnly, count: changedEntries.count)
            }
        }
    }

    @ViewBuilder private var list: some View {
        let shown = visible
        if shown.isEmpty {
            Text(emptyText)
                .foregroundStyle(theme.muted)
                .padding(.top, theme.spacing.xl)
        } else {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(shown) { section in
                    ShortcutSectionLabel(title: section.title, locked: section.locked)
                        .background(alignment: .topLeading) { measure(section) }
                    ForEach(section.entries) { entry in
                        ShortcutEditorRow(
                            entry: entry,
                            keys: overrides.keys(entry),
                            changed: overrides.isChanged(entry),
                            edit: edit?.entry.id == entry.id ? edit : nil,
                            cursor: cursor == entry.id,
                            losing: losing(entry),
                            ghostty: ghostty(entry),
                            columns: columns(section.id),
                            record: { slot in startRecording(entry, slot: slot) },
                            reset: { reset(entry) },
                            focus: {
                                edit = nil
                                cursor = entry.id
                            },
                            replace: replace,
                            cancel: { edit = nil }
                        )
                        .id(entry.id)
                    }
                }
            }
            .onGeometryChange(for: CGFloat.self, of: \.size.width) { listWidth = $0 }
        }
    }

    /// The widest action, scope and idle key group of a section, from the views its rows draw.
    private func measure(_ section: ShortcutSection) -> some View {
        ZStack {
            ZStack {
                ForEach(section.entries) { entry in
                    Text(entry.shown)
                }
            }
            .fixedSize()
            .onGeometryChange(for: CGFloat.self, of: \.size.width) { widest[section.id, default: ShortcutWidths()].action = $0 }
            ZStack {
                ForEach(section.entries) { entry in
                    Text(entry.place)
                        .font(theme.uiSmall)
                }
            }
            .fixedSize()
            .onGeometryChange(for: CGFloat.self, of: \.size.width) { widest[section.id, default: ShortcutWidths()].place = $0 }
            ZStack {
                ForEach(section.entries) { entry in
                    ShortcutKeys(entry: entry, keys: overrides.keys(entry), changed: overrides.isChanged(entry), plus: true)
                }
            }
            .fixedSize()
            .onGeometryChange(for: CGFloat.self, of: \.size.width) { widest[section.id, default: ShortcutWidths()].keys = $0 }
        }
        .hidden()
        .accessibilityHidden(true)
        .allowsHitTesting(false)
    }

    /// Before an action of a section takes two lines, the column of the keys and then the column of the scope give
    /// it their free width, in every row of that section.
    private func columns(_ section: String) -> (place: CGFloat, keys: CGFloat) {
        let place = ShortcutColumns.place(theme), keys = ShortcutColumns.keys(theme)
        guard let widths = widest[section], listWidth > 0 else { return (place, keys) }
        let room = listWidth - theme.spacing.l * 4
        if widths.action + place + max(keys, widths.keys) <= room { return (place, max(keys, widths.keys)) }
        if widths.action + place + widths.keys <= room { return (place, widths.keys) }
        return (min(place, widths.place), widths.keys)
    }

    private var emptyText: String {
        if case .recording = byKey { return "Type a key to see every action that uses it." }
        if let key = byKey?.key { return "No action uses \(ShortcutCatalog.label(key))." }
        return query.isEmpty ? "No changed keys." : "No action matches “\(query)”."
    }

    private func losing(_ entry: ShortcutEntry) -> String? {
        guard let conflict = edit?.conflict, conflict.other.id == entry.id else { return nil }
        return "loses \(ShortcutCatalog.label(conflict.key)) on Replace"
    }

    private func ghostty(_ entry: ShortcutEntry) -> String? {
        guard entry.editable, overrides.isChanged(entry) else { return nil }
        return overrides.keys(entry).map(ShortcutCatalog.label).first(where: overrides.ghosttyBinds.contains)
    }

    private func startRecording(_ entry: ShortcutEntry, slot: Int) {
        cursor = entry.id
        byKey = nil
        searchFocused = false
        edit = KeyEdit(entry: entry, slot: slot, was: overrides.keys(entry).indices.contains(slot) ? ShortcutCatalog.label(overrides.keys(entry)[slot]) : nil)
    }

    private func reset(_ entry: ShortcutEntry) {
        let others = entry.defaults.compactMap { overrides.owner(of: ShortcutCatalog.label($0), except: entry, in: allEntries) }
        guard let other = others.first, let key = entry.defaults.first(where: { overrides.keys(other).map(ShortcutCatalog.label).contains(ShortcutCatalog.label($0)) }) else {
            edit = nil
            return overrides.reset(entry)
        }
        edit = KeyEdit(entry: entry, slot: 0, was: nil, conflict: KeyEdit.Conflict(key: key, other: other, reset: true))
    }

    private func replace() {
        guard let edit, let conflict = edit.conflict else { return }
        if conflict.reset {
            overrides.reset(edit.entry, taking: [conflict.other])
        } else {
            overrides.replace(conflict.key, at: edit.slot, for: edit.entry, taking: conflict.other)
        }
        self.edit = nil
    }

    private func resetAll() {
        let changed = changedEntries
        guard !changed.isEmpty else { return }
        let names = changed.map(\.action)
        let list = names.count == 1 ? names[0] : names.dropLast().joined(separator: ", ") + " and " + names[names.count - 1]
        let noun = changed.count == 1 ? "key" : "keys"
        let window = NSApp.keyWindow
        Task {
            guard await Confirmation.ask("Reset \(changed.count) changed \(noun)?", detail: "\(list) go back to \(changed.count == 1 ? "its default" : "their defaults").", action: "Reset \(changed.count) \(noun)", destructive: true, window: window) else { return }
            edit = nil
            changedOnly = false
            overrides.resetAll()
        }
    }

    private func handle(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags
        let plain = flags.intersection([.command, .control, .option, .shift]).isEmpty
        if let edit {
            if edit.conflict != nil {
                if event.keyCode == 36 { replace() }
                if event.keyCode == 53 { self.edit = nil }
                return true
            }
            if event.keyCode == 53, plain { self.edit = nil; return true }
            if event.keyCode == 51, plain {
                overrides.set(nil, at: edit.slot, for: edit.entry)
                self.edit = nil
                return true
            }
            record(event, into: edit)
            return true
        }
        if case .recording = byKey {
            if event.keyCode == 53, plain { byKey = nil; return true }
            byKey = name(of: event).map(ByKey.key)
            return true
        }
        if !searchFocused, event.window?.firstResponder is NSTextView { return false }
        if byKey != nil, event.keyCode == 53, plain, !searchFocused {
            byKey = nil
            return true
        }
        if searchFocused, event.keyCode == 125, plain {
            searchFocused = false
            cursor = visibleIDs.first
            return true
        }
        if !searchFocused, let step = step(event) {
            moveCursor(step)
            return true
        }
        if !searchFocused, event.keyCode == 36, plain, let entry = cursorEntry {
            if entry.editable { startRecording(entry, slot: 0) }
            return true
        }
        if !searchFocused, plain, event.charactersIgnoringModifiers == "/" {
            searchFocused = true
            return true
        }
        return false
    }

    private var visibleIDs: [String] {
        visible.flatMap(\.entries).map(\.id)
    }

    private var cursorEntry: ShortcutEntry? {
        guard let cursor, visibleIDs.contains(cursor) else { return nil }
        return allEntries.first { $0.id == cursor }
    }

    private func step(_ event: NSEvent) -> Int? {
        guard event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return nil }
        switch event.keyCode {
        case 38: return 1
        case 40: return -1
        case 125 where cursor != nil: return 1
        case 126 where cursor != nil: return -1
        default: return nil
        }
    }

    private func moveCursor(_ step: Int) {
        let ids = visibleIDs
        guard !ids.isEmpty else { return }
        guard let cursor, let index = ids.firstIndex(of: cursor) else {
            self.cursor = step > 0 ? ids.first : ids.last
            return
        }
        self.cursor = ids[min(max(index + step, 0), ids.count - 1)]
    }

    private func record(_ event: NSEvent, into edit: KeyEdit) {
        guard let key = name(of: event) else {
            self.edit?.refusal = "Clubmate can't use that key. Press another key."
            return
        }
        switch overrides.check(key, at: edit.slot, for: edit.entry, in: allEntries) {
        case .ok:
            overrides.set(key, at: edit.slot, for: edit.entry)
            self.edit = nil
        case .refused(let message):
            self.edit?.refusal = message
        case .conflict(let other):
            self.edit?.refusal = nil
            self.edit?.conflict = KeyEdit.Conflict(key: key, other: other, reset: false)
        }
    }

    private func name(of event: NSEvent) -> String? {
        let flags = event.modifierFlags
        return KeyCombo.name(keyCode: event.keyCode, command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift))
    }

    private func loadGhosttyBinds() {
        overrides.ghosttyBinds = GhosttyKeybinds.labels(in: GhosttyApp.shared.configText)
    }
}

private enum ByKey: Equatable {
    case recording
    case key(String)

    var key: String? {
        if case .key(let key) = self { return key }
        return nil
    }
}

struct KeyEdit: Equatable {
    struct Conflict: Equatable {
        let key: String
        let other: ShortcutEntry
        let reset: Bool
    }

    let entry: ShortcutEntry
    let slot: Int
    let was: String?
    var refusal: String?
    var conflict: Conflict?
}

private struct ShortcutWidths: Equatable {
    var action: CGFloat = 0
    var place: CGFloat = 0
    var keys: CGFloat = 0
}

private enum ShortcutColumns {
    static func place(_ theme: Theme) -> CGFloat { (theme.uiSize * 23 / 3).rounded() }
    static func keys(_ theme: Theme) -> CGFloat { max(theme.uiSize * 8, 288 - theme.uiSize * 10) }
    static func row(_ theme: Theme) -> CGFloat { theme.control + theme.spacing.xs }
}

private struct ShortcutSectionLabel: View {
    let title: String
    let locked: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            if locked {
                Image(systemName: "lock")
                    .font(.system(size: theme.uiSize - 1))
            }
            Text(title)
                .lineLimit(1)
                .truncationMode(.tail)
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .padding(.horizontal, theme.spacing.l)
        .padding(.top, theme.spacing.xl + theme.spacing.s)
        .padding(.bottom, theme.spacing.s)
    }
}

private struct ShortcutEditorRow: View {
    let entry: ShortcutEntry
    let keys: [String]
    let changed: Bool
    let edit: KeyEdit?
    let cursor: Bool
    let losing: String?
    let ghostty: String?
    let columns: (place: CGFloat, keys: CGFloat)
    let record: (Int) -> Void
    let reset: () -> Void
    let focus: () -> Void
    let replace: () -> Void
    let cancel: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            row
            if let edit, edit.conflict == nil {
                caption(edit)
                    .padding(.horizontal, theme.spacing.l)
            } else if let ghostty, edit == nil {
                Text("Ghostty also binds \(ghostty).")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.warningInk)
                    .padding(.horizontal, theme.spacing.l)
            }
            if let edit, let conflict = edit.conflict {
                ConflictCard(entry: entry, keys: keys, conflict: conflict, replace: replace, cancel: cancel)
                    .padding(.vertical, theme.spacing.s)
            }
        }
    }

    private var row: some View {
        Group {
            if edit == nil {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    action.wholeText().frame(maxWidth: .infinity, alignment: .leading)
                    place
                    ViewThatFits(in: .horizontal) {
                        keysView(hint: hint)
                        keysView(hint: nil)
                    }
                    .frame(width: columns.keys, alignment: .trailing)
                }
            } else {
                // The controls of a recording are wider than the column: then they stand under the action.
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                        action.fixedSize().frame(maxWidth: .infinity, alignment: .leading)
                        place
                        keysView(hint: nil)
                            .fixedSize()
                            .frame(minWidth: columns.keys, alignment: .trailing)
                    }
                    VStack(alignment: .trailing, spacing: theme.spacing.s) {
                        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                            action.wholeText().frame(maxWidth: .infinity, alignment: .leading)
                            place
                            Color.clear.frame(width: columns.keys, height: 0)
                        }
                        keysView(hint: nil)
                    }
                }
            }
        }
        .padding(.horizontal, theme.spacing.l)
        .padding(.vertical, theme.spacing.s)
        .frame(minHeight: ShortcutColumns.row(theme))
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(cursor && edit == nil ? theme.selectedIdle : hovering && entry.editable && edit == nil ? theme.hover : .clear))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(edit != nil ? theme.accent : cursor ? theme.toneBorder(theme.accent) : .clear, lineWidth: theme.focusRing))
        .contentShape(Rectangle())
        .onTapGesture(perform: focus)
        .onHover { hovering = $0 }
        .testNode("shortcuts.row.\(entry.id)", role: "row", label: cursor ? "\(entry.action) · cursor" : entry.action)
    }

    private var action: some View {
        Text(entry.shown)
            .foregroundStyle(entry.editable ? theme.foreground : theme.text2)
            .help(entry.detail.isEmpty ? entry.action : "\(entry.action)\n\(entry.detail)")
    }

    private var place: some View {
        Text(entry.place)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .wholeText()
            .help(entry.detail.isEmpty ? entry.place : entry.detail)
            .frame(width: columns.place, alignment: .leading)
    }

    private var hint: String? {
        guard entry.editable, !changed, hovering || cursor else { return nil }
        return cursor && !hovering ? "↩ to change" : "click to change"
    }

    private func keysView(hint: String?) -> some View {
        ShortcutKeys(entry: entry, keys: keys, changed: changed, edit: edit, losing: losing, hint: hint, plus: hovering && edit == nil, measuring: false, record: record, reset: reset)
    }

    private func caption(_ edit: KeyEdit) -> some View {
        Group {
            if let refusal = edit.refusal {
                Text(refusal)
                    .foregroundStyle(theme.dangerInk)
            } else {
                Text("⎋ cancel · ⌫ no key · click elsewhere keeps \(edit.was ?? "no key")")
                    .foregroundStyle(theme.muted)
            }
        }
        .font(theme.uiSmall)
        .lineLimit(2)
        .testNode("shortcuts.caption", role: "text", label: edit.refusal ?? "recording")
    }
}

private struct ShortcutKeys: View {
    let entry: ShortcutEntry
    let keys: [String]
    let changed: Bool
    var edit: KeyEdit?
    var losing: String?
    var hint: String?
    var plus = false
    var measuring = true
    var record: (Int) -> Void = { _ in }
    var reset: () -> Void = {}

    @Environment(\.theme) private var theme

    private var recording: Bool { edit != nil && edit?.conflict == nil }

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            if !entry.editable {
                Image(systemName: "lock")
                    .font(.system(size: theme.uiSize - 1))
                    .foregroundStyle(theme.faint)
                ForEach(keys, id: \.self) { key in
                    Text(ShortcutCatalog.label(key))
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
            } else {
                if let losing {
                    Text(losing)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.warningInk)
                } else if let was = edit?.was, edit != nil {
                    Text("was \(was)")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                } else if changed {
                    tested(ResetKeyButton(old: entry.defaults.map(ShortcutCatalog.label).joined(separator: " "), action: reset), "shortcuts.reset.\(entry.id)", "reset")
                } else if let hint {
                    Text(hint)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                }
                if plus, keys.count < ShortcutOverrides.maxKeys, !keys.isEmpty {
                    GhostButton(label: "+") { record(keys.count) }
                        .help("Add a second key")
                }
                ForEach(Array(keys.enumerated()), id: \.offset) { index, key in
                    if recording, edit?.slot == index {
                        RecordingField()
                    } else {
                        tested(KeyCapButton(label: ShortcutCatalog.label(edit?.slot == index ? edit?.conflict?.key ?? key : key), warning: edit?.conflict != nil && edit?.slot == index) { record(index) }, "shortcuts.cap.\(entry.id).\(index)", ShortcutCatalog.label(key))
                    }
                }
                if keys.isEmpty || (recording && edit?.slot == keys.count) || (edit?.conflict != nil && edit?.slot == keys.count) {
                    if recording {
                        RecordingField()
                    } else if let conflict = edit?.conflict {
                        KeyCapButton(label: ShortcutCatalog.label(conflict.key), warning: true) {}
                    } else {
                        tested(KeyCapButton(label: "no key", muted: true) { record(0) }, "shortcuts.cap.\(entry.id).0", "no key")
                    }
                }
            }
        }
    }

    @ViewBuilder private func tested(_ view: some View, _ id: String, _ label: String) -> some View {
        if measuring {
            view
        } else {
            view.testNode(id, role: "button", label: label)
        }
    }
}

private struct KeyCapButton: View {
    let label: String
    var warning = false
    var muted = false
    let action: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Text(label)
                .font(theme.uiSmall)
                .foregroundStyle(muted ? theme.muted : theme.foreground)
                .lineLimit(1)
                .padding(.horizontal, theme.spacing.m)
                .frame(minWidth: theme.control * 3 / 2, minHeight: theme.rowHeight)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(warning ? theme.toneBg(theme.warningInk) : theme.surface2))
                .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(warning ? theme.warningInk : theme.borderStrong, lineWidth: warning ? theme.focusRing : 1))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Click to change")
    }
}

private struct RecordingField: View {
    @Environment(\.theme) private var theme

    var body: some View {
        Text("Type a key")
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .lineLimit(1)
            .padding(.horizontal, theme.spacing.m)
            .frame(minWidth: theme.uiSize * 8, minHeight: theme.rowHeight, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.background))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.accent))
            .background(RoundedRectangle(cornerRadius: theme.radius.s).stroke(theme.toneBg(theme.accent), lineWidth: 6))
            .testNode("shortcuts.recording", role: "text", label: "Type a key")
    }
}

private struct ResetKeyButton: View {
    let old: String
    let action: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "arrow.counterclockwise")
                Text(old.isEmpty ? "no key" : old)
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.text2)
            .padding(.horizontal, theme.spacing.s)
            .frame(minHeight: theme.rowHeight)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Back to \(old.isEmpty ? "no key" : old)")
    }
}

private struct GhostButton: View {
    let label: String
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Text(label)
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
                .padding(.horizontal, theme.spacing.m)
                .frame(minHeight: theme.rowHeight)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(hovering ? theme.hover : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
    }
}

private struct ConflictCard: View {
    let entry: ShortcutEntry
    let keys: [String]
    let conflict: KeyEdit.Conflict
    let replace: () -> Void
    let cancel: () -> Void

    @Environment(\.theme) private var theme

    private var label: String { ShortcutCatalog.label(conflict.key) }

    private var outcome: String {
        let remaining = ShortcutOverrides.shared.keys(conflict.other).map(ShortcutCatalog.label).filter { $0 != label }
        let left = remaining.isEmpty ? "\(conflict.other.action) is left without a key." : "\(conflict.other.action) keeps \(remaining.joined(separator: " "))."
        return "Replace gives it to \(entry.action); \(left)"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                Image(systemName: "exclamationmark.triangle")
                    .foregroundStyle(theme.warningInk)
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    Text("\(label) is already \(conflict.other.action) (\(conflict.other.scopeLabel)).")
                        .foregroundStyle(theme.foreground)
                    Text(outcome)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.text2)
                }
                .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: theme.spacing.l) {
                CardButton(label: "Replace", shortcut: "↩", tone: .primary, action: replace)
                    .testNode("shortcuts.replace", role: "button", label: "Replace")
                CardButton(label: "Cancel", shortcut: "⎋", action: cancel)
            }
            .padding(.leading, theme.uiSize + theme.spacing.m)
        }
        .padding(theme.spacing.xl)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(theme.toneBg(theme.warningInk)))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).strokeBorder(theme.toneBorder(theme.warningInk)))
        .testNode("shortcuts.conflict", role: "group", label: "\(label) is already \(conflict.other.action)")
    }
}

private struct ByKeyButton: View {
    let byKey: ByKey?
    let action: () -> Void

    @Environment(\.theme) private var theme

    private var label: String {
        switch byKey {
        case .recording: "Type a key"
        case .key(let key): "\(ShortcutCatalog.label(key)) ✕"
        case nil: "By key"
        }
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: "keyboard")
                Text(label)
                    .lineLimit(1)
            }
            .foregroundStyle(byKey == nil ? theme.text2 : theme.foreground)
            .padding(.horizontal, theme.spacing.l)
            .frame(height: theme.control)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.surface2))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(byKey == .recording ? theme.accent : theme.borderStrong))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help(byKey == nil ? "Type a key to list every action that uses it" : "Show every action again (⎋)")
        .testNode("shortcuts.by-key", role: "button", label: label)
    }
}

private struct ShortcutsFilter: View {
    @Binding var changedOnly: Bool
    let count: Int

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.xs) {
            segment("All", on: !changedOnly) { changedOnly = false }
            segment("Changed \(count)", on: changedOnly) { changedOnly = true }
                .testNode("shortcuts.changed", role: "button", label: "Changed \(count)")
        }
        .padding(theme.spacing.xs)
        .frame(height: theme.control)
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong))
        .fixedSize()
    }

    private func segment(_ title: String, on: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .foregroundStyle(on ? theme.foreground : theme.text2)
                .padding(.horizontal, theme.spacing.l)
                .frame(maxHeight: .infinity)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(on ? theme.selected : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

private struct ShortcutsFooter: View {
    @Environment(\.theme) private var theme

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: theme.spacing.l) {
                note
                    .frame(minWidth: 0, idealWidth: theme.uiSize * 15, maxWidth: .infinity, alignment: .leading)
                pointers
            }
            VStack(alignment: .leading, spacing: theme.spacing.m) {
                note
                pointers
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, theme.spacing.xl)
        .overlay(alignment: .top) { Rectangle().fill(theme.border).frame(height: 1) }
        .padding(.horizontal, SettingsMetrics.page.leading + SettingsMetrics.inset)
    }

    private var note: some View {
        Text("Terminal and editor keys live in their own config.")
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .lineLimit(3)
            .fixedSize(horizontal: false, vertical: true)
    }

    private var pointers: some View {
        HStack(spacing: theme.spacing.l) {
            ForEach(ShortcutPointer.all) { pointer in
                Button { NSWorkspace.shared.open(pointer.url) } label: {
                    HStack(spacing: theme.spacing.m) {
                        Image(systemName: pointer.icon)
                        Text(pointer.title)
                            .lineLimit(1)
                        Image(systemName: "arrow.up.right.square")
                    }
                    .foregroundStyle(theme.text2)
                    .padding(.horizontal, theme.spacing.l)
                    .frame(height: theme.control)
                    .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .fixedSize()
                .help(pointer.detail)
            }
        }
    }
}

private struct ShortcutPointer: Identifiable {
    let title: String
    let detail: String
    let anchor: String
    let icon: String

    var id: String { anchor }

    var url: URL {
        URL(string: "https://github.com/ggfarmco/clubmate/blob/main/docs/shortcuts.md#\(anchor)")!
    }

    static let all = [
        ShortcutPointer(title: "Neovim keys", detail: "Clubmate's Neovim distribution, leader , in docs/shortcuts.md", anchor: "nvim-clubmate-distribution-leader-", icon: "chevron.left.forwardslash.chevron.right"),
        ShortcutPointer(title: "Ghostty", detail: "Terminals keep Ghostty's own keys, except ⌘W", anchor: "app-and-windows", icon: "apple.terminal"),
    ]
}
