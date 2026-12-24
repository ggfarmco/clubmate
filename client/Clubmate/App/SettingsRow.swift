import SwiftUI

import ClubmateKit

struct SDUISettingsRows: View {
    let page: SettingsPage
    let tree: SDUINode
    let slot: String
    let rev: Int64
    let send: UIEventSink
    var group: String?

    @State private var drafts = ComposerDrafts()
    @Environment(EventBanner.self) private var banner: EventBanner?
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.openPage) private var openPage
    @Environment(\.theme) private var theme

    var body: some View {
        let sections = SettingsTree.sections(tree)
        Group {
            if let group {
                SettingsFold(page: page, title: group, summary: "") {
                    ForEach(sections.indices, id: \.self) { items(sections[$0].items) }
                }
            } else {
                ForEach(sections.indices, id: \.self) { section(sections[$0]) }
            }
        }
        .environment(\.theme, theme.withoutGutter())
        .environment(\.sduiDispatch, SDUIDispatch(slot: slot, workspaceID: "", sink: send, banner: banner, openPage: openPage))
        .environment(\.sduiParent, slot)
    }

    @ViewBuilder private func section(_ section: SettingsSection) -> some View {
        switch section.kind {
        case .main:
            SettingsSurface { items(section.items) }
        case .loose:
            SettingsRows { items(section.items) }
        case .group:
            SettingsFold(page: page, title: section.title, summary: section.summary, forced: section.sheet != nil) {
                items(section.items)
                if let sheet = section.sheet, let id = sheet.id {
                    SheetNodeView(node: sheet)
                        .environment(\.theme, theme)
                        .padding(.horizontal, SettingsMetrics.inset)
                        .padding(.top, theme.spacing.l)
                        .id("\(slot)/\(id)")
                        .onAppear { navigator.scroll(to: "\(slot)/\(id)") }
                }
            }
        }
    }

    private func items(_ items: [SettingsItem]) -> some View {
        ForEach(items.indices, id: \.self) { index in
            switch items[index] {
            case .row(let row):
                SDUISettingsRow(row: row, anchor: "\(slot)/\(row.anchor ?? String(index))")
            case .banner(let banner):
                SettingsBannerRow(banner: banner)
            case .other(let node):
                SDUIView(node: node, slot: slot, workspaceID: "", rev: rev, drafts: drafts, send: send)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, SettingsMetrics.inset)
                    .padding(.vertical, theme.spacing.s)
            }
        }
    }
}

private struct SDUISettingsRow: View {
    let row: SettingsTreeRow
    let anchor: String

    @Environment(\.theme) private var theme

    private var indent: CGFloat { row.indented ? SettingsRadio.side + theme.spacing.l : 0 }

    var body: some View {
        SettingsLabelRow(anchor: anchor, title: row.radio == nil ? row.title : "", caption: row.radio == nil ? row.caption : [], indent: indent, tight: row.radio != nil || row.indented) {
            if let radio = row.radio { SettingsRadio(node: radio) }
        } control: {
            controls
        } below: {
            if row.radio != nil, !row.caption.isEmpty {
                SettingsCaption(row.caption).padding(.leading, SettingsRadio.side + theme.spacing.l)
            }
            ForEach(row.extra.indices, id: \.self) { index in
                SDUINodeView(node: row.extra[index]).padding(.top, theme.spacing.s)
            }
        }
    }

    private var controls: some View {
        ForEach(row.controls.indices, id: \.self) { index in
            SDUISettingsControl(node: row.controls[index], title: row.title, safe: row.safe || index > 0)
        }
    }
}

struct SettingsBannerRow: View {
    let banner: SettingsBanner

    private static let icon: CGFloat = 44

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .center, spacing: SettingsMetrics.inset) {
            SymbolIcon(name: banner.icon, size: Self.icon)
                .foregroundStyle(theme.accentInk)
                .frame(width: Self.icon, height: Self.icon)
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                Text(banner.title)
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                SettingsCaption(banner.caption)
                ForEach(banner.extra.indices, id: \.self) { SDUINodeView(node: banner.extra[$0]) }
            }
        }
        .padding(.leading, theme.spacing.l)
        .padding(.trailing, SettingsMetrics.inset)
        .padding(.bottom, theme.spacing.s)
    }
}

private struct SettingsRadio: View {
    static let side: CGFloat = 14

    let node: SDUINode

    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    private var on: Bool { node.bool("on") == true }
    private var label: String { node.string("label") ?? "" }

    var body: some View {
        Button(action: pick) {
            HStack(spacing: theme.spacing.l) {
                ZStack {
                    Circle().fill(on ? theme.accent : theme.background)
                    if on {
                        Circle().fill(theme.onAccent).frame(width: 6, height: 6)
                    } else {
                        Circle().strokeBorder(theme.borderStrong, lineWidth: 1)
                    }
                }
                .frame(width: Self.side, height: Self.side)
                Text(label)
                    .font(theme.ui)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
            }
            .frame(minHeight: theme.control)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .disabled(node.bool("disabled") == true)
        .accessibilityLabel(label)
        .accessibilityAddTraits(on ? .isSelected : [])
        .settingsControl("radio", run: pick)
        .testNode("settings.radio.\(label)", role: "radio", label: on ? "on" : "off")
    }

    private func pick() {
        guard !on, let value = node.string("value") else { return }
        dispatch(node, .change(value))
    }
}

private struct SDUISettingsControl: View {
    let node: SDUINode
    let title: String
    let safe: Bool

    @State private var value = ""
    @State private var isOn = false
    @State private var text = ""
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    private var options: [(value: String, label: String)] { node.options().map { ($0.value, $0.label) } }

    var body: some View {
        control
            .disabled(node.bool("disabled") == true)
            .onChange(of: node.string("value"), initial: true) { _, current in
                value = current ?? ""
                text = current ?? ""
            }
            .onChange(of: node.bool("value"), initial: true) { _, current in isOn = current ?? false }
    }

    @ViewBuilder private var control: some View {
        switch node.type {
        case "toggle" where (node.string("label") ?? "").isEmpty && node.string("style") == nil:
            SettingsSwitch(title: title, isOn: isOn, safe: safe) { on in
                isOn = on
                dispatch(node, .toggle(on)) { taken in
                    if !taken, isOn == on { isOn = node.bool("value") ?? false }
                }
            }
        case "select" where node.string("shortcut") == nil:
            if node.bool("segmented") == true, options.count <= 3 {
                SettingsSegmented(title: title, selection: value, options: options, set: choose)
            } else {
                SettingsPicker(title: title, selection: value, options: options, set: choose)
            }
        case "button" where node.children.isEmpty && node.string("shortcut") == nil:
            let press = ButtonPress(node: node, dispatch: dispatch, form: nil)
            SettingsButton(label: press.loading ?? node.string("label") ?? "", icon: node.string("icon"), kind: kind, safe: safe, action: press.click)
                .disabled(press.disabled)
        case "textField" where node.props["lines"] == nil && node.bool("live") != true && node.bool("drop") != true:
            SettingsTextField(title: title, text: $text, prompt: node.string("placeholder") ?? "", secure: node.bool("secure") == true, submit: submit, left: leave)
        case "text":
            Text(node.string("text") ?? "")
                .font(theme.uiSmall)
                .foregroundStyle(theme.tone(node.string("tone")) ?? theme.text2)
                .lineLimit(1)
        default:
            SDUINodeView(node: node)
        }
    }

    private var kind: SettingsButtonStyle.Kind {
        switch node.string("variant") {
        case "primary": .primary
        case "danger": .danger
        case "ghost": .ghost
        default: .secondary
        }
    }

    private func choose(_ next: String) {
        guard next != value else { return }
        value = next
        dispatch(node, .change(next)) { taken in
            if !taken, value == next { value = node.string("value") ?? "" }
        }
    }

    private func leave() {
        let stored = node.string("value") ?? ""
        if node.bool("secure") == true {
            text = stored
        } else if text != stored {
            submit()
        }
    }

    private func submit() {
        dispatch(node, .submit(.string(text)))
        if node.bool("secure") == true { text = "" }
    }
}
