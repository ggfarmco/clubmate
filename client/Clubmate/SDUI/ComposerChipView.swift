import AppKit
import SwiftUI

import ClubmateKit
import ClubmateShared

struct ComposerChip: View {
    let parts: [ComposerChipPart]
    let node: SDUINode
    let pickers: [SDUIPicker]

    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme
    @State private var panel: String?

    private static let inlineOptions = 6

    var body: some View {
        FlowLayout(spacing: theme.spacing.s, rowSpacing: theme.spacing.xs) {
            ForEach(Array(parts.enumerated()), id: \.element.id) { index, part in
                HStack(spacing: theme.spacing.s) {
                    self.part(part)
                    if index < parts.count - 1 {
                        if index == 0 {
                            theme.border.frame(width: 1, height: theme.rowHeight / 2)
                        } else {
                            Text("·").foregroundStyle(theme.faint)
                        }
                    }
                }
            }
        }
        .font(theme.uiSmall)
        .lineLimit(1)
    }

    @ViewBuilder private func part(_ part: ComposerChipPart) -> some View {
        switch part.menu {
        case "mode": modeMenu(part)
        case "model": columnsButton(part)
        case .some: listMenu(part)
        case nil:
            Text(part.text)
                .foregroundStyle(part.nonDefault ? theme.warningInk : theme.faint)
                .truncationMode(.tail)
                .help(part.help ?? part.text)
                .accessibilityLabel("\(part.title): \(part.text)")
        }
    }

    private func label(_ part: ComposerChipPart, open: Bool = false) -> some View {
        ChipLabel(text: part.text, nonDefault: part.nonDefault, arrow: open, open: open)
    }

    private func menuID(_ part: ComposerChipPart) -> String {
        "\(node.id ?? "composer").chip.\(part.id)"
    }

    private func modeMenu(_ part: ComposerChipPart) -> some View {
        let modes = node.modes()
        let current = node.string("mode")
        return Menu {
            ForEach(modes) { mode in
                Toggle(mode.label, isOn: Binding(get: { mode.value == current }, set: { _ in
                    dispatch(node, .named("mode", .object(["mode": .string(mode.value)])))
                }))
            }
        } label: {
            label(part)
        }
        .chipMenu(title: part.title, text: part.text, help: part.help)
        .testMenu(menuID(part), modes.map { LayoutMenuItem(title: $0.label, checked: $0.value == current) })
    }

    private func listMenu(_ part: ComposerChipPart) -> some View {
        let items = part.pickers(in: pickers)
        return Menu {
            ForEach(items) { picker in pickerItem(picker) }
        } label: {
            label(part)
        }
        .chipMenu(title: part.title, text: part.text, help: part.help)
        .testMenu(menuID(part), items.map(Self.menuItem))
    }

    private func columnsButton(_ part: ComposerChipPart) -> some View {
        let items = part.pickers(in: pickers)
        let open = panel == part.id
        return Button {
            panel = open ? nil : part.id
        } label: {
            label(part, open: open)
        }
        .buttonStyle(.plain)
        .help("\(part.text)\n\(part.help ?? part.title)")
        .accessibilityLabel("\(part.title): \(part.text)")
        .popover(isPresented: Binding(get: { panel == part.id }, set: { if !$0 { panel = nil } }), arrowEdge: .top) {
            ChipColumnsPanel(id: menuID(part), columns: items, note: part.help, pick: set, close: { panel = nil })
                .environment(\.theme, theme)
        }
        .testMenu(menuID(part), items.map(Self.menuItem))
    }

    @ViewBuilder private func pickerItem(_ picker: SDUIPicker) -> some View {
        if picker.toggle {
            Toggle(picker.title ?? picker.id, isOn: Binding(get: { picker.isOn }, set: { on in set(picker, on ? "true" : "false") }))
                .help(picker.help ?? picker.label)
        } else if picker.options.count > Self.inlineOptions {
            Menu(picker.label) { options(picker) }
                .help(picker.help ?? picker.label)
        } else {
            Section(picker.title ?? "") { options(picker) }
        }
    }

    private func options(_ picker: SDUIPicker) -> some View {
        ForEach(picker.options) { option in
            Toggle(option.label, isOn: Binding(get: { option.value == picker.value }, set: { _ in set(picker, option.value) }))
        }
    }

    private func set(_ picker: SDUIPicker, _ value: String) {
        dispatch(node, .named("config", .object(["id": .string(picker.id), "value": .string(value)])))
    }

    private static func menuItem(_ picker: SDUIPicker) -> LayoutMenuItem {
        guard !picker.toggle else { return LayoutMenuItem(title: picker.title ?? picker.id, checked: picker.isOn) }
        return LayoutMenuItem(title: picker.title ?? picker.id, children: picker.options.map { LayoutMenuItem(title: $0.label, checked: $0.value == picker.value) })
    }
}

struct ChipLabel: View {
    let text: String
    var nonDefault = false
    var arrow = false
    var open = false

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.xs) {
            Text(text)
                .foregroundStyle(nonDefault ? theme.warningInk : theme.muted)
                .truncationMode(.tail)
            if arrow {
                Image(systemName: "chevron.down")
                    .foregroundStyle(theme.muted)
            }
        }
        .padding(.horizontal, theme.spacing.xs)
        .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(open ? theme.hover : .clear))
        .contentShape(Rectangle())
    }
}

extension View {
    func chipMenu(title: String, text: String, help: String? = nil) -> some View {
        menuStyle(.button)
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .fixedSize(horizontal: false, vertical: true)
            .help("\(text)\n\(help ?? title)")
            .accessibilityLabel("\(title): \(text)")
    }
}

struct ChipColumnsPanel: View {
    let id: String
    let columns: [SDUIPicker]
    let note: String?
    let pick: (SDUIPicker, String) -> Void
    let close: () -> Void

    @Environment(\.theme) private var theme
    @State private var column = 0
    @State private var row = 0

    private static let visibleRows = 8
    private static let noteWidth: CGFloat = 260

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top, spacing: 0) {
                ForEach(Array(columns.enumerated()), id: \.element.id) { index, picker in
                    if index > 0 {
                        theme.border.frame(width: 1)
                    }
                    self.column(picker, at: index)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            if let note {
                theme.border.frame(height: 1)
                Text(note)
                    .lineLimit(nil)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .frame(width: Self.noteWidth, alignment: .leading)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(theme.gutter)
            }
        }
        .padding(.vertical, theme.spacing.s)
        .background(theme.surface3)
        .keyMonitor(active: !columns.isEmpty, handle: key)
        .onAppear {
            column = 0
            row = current(in: 0)
        }
    }

    private func current(in index: Int) -> Int {
        guard columns.indices.contains(index) else { return 0 }
        let picker = columns[index]
        return picker.options.firstIndex { $0.value == picker.value } ?? 0
    }

    private func column(_ picker: SDUIPicker, at index: Int) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(picker.title ?? picker.id)
                .font(theme.uiSmall)
                .foregroundStyle(theme.faint)
                .lineLimit(1)
                .padding(.horizontal, theme.gutter)
                .frame(height: theme.rowHeight)
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(picker.options.enumerated()), id: \.element.id) { at, option in
                            optionRow(picker, option, cursor: index == column && at == row)
                                .id(option.id)
                        }
                    }
                }
                .frame(height: theme.rowHeight * CGFloat(min(picker.options.count, Self.visibleRows)))
                .clipped()
                .onChange(of: row) { _, row in
                    if index == column, picker.options.indices.contains(row) { proxy.scrollTo(picker.options[row].id) }
                }
            }
        }
        .fixedSize(horizontal: true, vertical: false)
    }

    private func optionRow(_ picker: SDUIPicker, _ option: SDUIOption, cursor: Bool) -> some View {
        let selected = option.value == picker.value
        return Button {
            pick(picker, option.value)
        } label: {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: "checkmark")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.accentInk)
                    .opacity(selected ? 1 : 0)
                Text(option.label)
                    .lineLimit(1)
                    .truncationMode(.label)
                Spacer(minLength: 0)
            }
            .font(theme.ui)
            .foregroundStyle(theme.foreground)
            .padding(.horizontal, theme.spacing.m)
            .frame(height: theme.rowHeight)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(selected ? theme.selected : cursor ? theme.hover : .clear))
            .overlay {
                if cursor {
                    RoundedRectangle(cornerRadius: theme.radius.s).stroke(theme.accent, lineWidth: theme.focusRing)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, theme.spacing.s)
        .help(option.label)
        .testRow("\(id).\(picker.id).\(option.value)", label: option.label, selected: selected, focused: cursor)
    }

    private func key(_ event: NSEvent) -> Bool {
        guard event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return false }
        switch (event.keyCode, event.charactersIgnoringModifiers) {
        case (125, _), (_, "j"): move(by: 1)
        case (126, _), (_, "k"): move(by: -1)
        case (123, _), (_, "h"): switchColumn(by: -1)
        case (124, _), (_, "l"): switchColumn(by: 1)
        case (36, _), (76, _):
            let picker = columns[column]
            if picker.options.indices.contains(row) { pick(picker, picker.options[row].value) }
            close()
        case (53, _): close()
        default: return false
        }
        return true
    }

    private func move(by step: Int) {
        let count = columns[column].options.count
        guard count > 0 else { return }
        row = min(max(row + step, 0), count - 1)
    }

    private func switchColumn(by step: Int) {
        let next = min(max(column + step, 0), columns.count - 1)
        guard next != column else { return }
        column = next
        row = current(in: next)
    }
}
