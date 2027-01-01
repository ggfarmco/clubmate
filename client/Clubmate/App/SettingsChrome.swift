import AppKit
import SwiftUI

import ClubmateKit

enum SettingsMetrics {
    static let window = CGSize(width: 800, height: 600)
    static let titlebar: CGFloat = 38
    static let header: CGFloat = 56
    static let inset: CGFloat = 14
    static let gap: CGFloat = 12
    static let page = EdgeInsets(top: 8, leading: 24, bottom: 20, trailing: 24)

    static func sidebar(_ theme: Theme) -> CGFloat {
        200 + max(0, theme.uiSize - 12) * 12
    }

    static func width(_ theme: Theme) -> CGFloat {
        window.width - sidebar(theme) - page.leading - page.trailing
    }
}

struct SettingsPageView<Trailing: View, Content: View>: View {
    let title: String
    @ViewBuilder let trailing: Trailing
    @ViewBuilder let content: Content

    @State private var scrolled = false
    @State private var wide = false
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        VStack(spacing: 0) {
            SettingsPageHeader(title: title, scrolled: scrolled) { trailing }
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: SettingsMetrics.gap) {
                        content
                    }
                    .padding(SettingsMetrics.page)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentShape(Rectangle())
                    .onTapGesture { navigator.blur() }
                    .environment(\.settingsSummaryBelow, wide)
                    .environment(\.scrollProxy, proxy)
                }
                .scrollIndicators(.automatic)
                .clipped()
                .onScrollGeometryChange(for: Bool.self) { $0.contentOffset.y + $0.contentInsets.top > 1 } action: { _, now in scrolled = now }
                .onPreferenceChange(SettingsWideSummaryKey.self) { value in MainActor.assumeIsolated { wide = value } }
                .onPreferenceChange(SettingsPageRowsKey.self) { rows in MainActor.assumeIsolated { navigator.register(rows) } }
                .onChange(of: navigator.reveal, initial: true) { _, anchor in
                    guard let anchor else { return }
                    Task {
                        proxy.scrollTo(anchor)
                        navigator.revealed()
                    }
                }
            }
        }
    }
}

extension SettingsPageView where Trailing == EmptyView {
    init(title: String, @ViewBuilder content: () -> Content) {
        self.init(title: title, trailing: { EmptyView() }, content: content)
    }
}

struct SettingsPageHeader<Trailing: View>: View {
    let title: String
    var scrolled = false
    @ViewBuilder let trailing: Trailing

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.l) {
            Text(title)
                .font(theme.heading)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.label)
                .help(title)
                .layoutPriority(1)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: theme.spacing.l)
            trailing
        }
        .padding(.leading, SettingsMetrics.page.leading + SettingsMetrics.inset)
        .padding(.trailing, SettingsMetrics.page.trailing + SettingsMetrics.inset)
        .padding(.top, theme.spacing.xl)
        .frame(height: SettingsMetrics.header)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottom) {
            if scrolled { Rectangle().fill(theme.border).frame(height: 1) }
        }
        .testNode("settings.page", role: "header", label: title)
    }
}

struct SettingsSurface<Content: View>: View {
    @ViewBuilder let content: Content

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: 0) { content }
            .padding(.vertical, theme.spacing.l)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(theme.surface1, in: RoundedRectangle(cornerRadius: theme.radius.l))
            .padding(.bottom, theme.spacing.m)
    }
}

struct SettingsSectionTitle: View {
    let title: String

    @Environment(\.theme) private var theme

    init(_ title: String) {
        self.title = title
    }

    var body: some View {
        Text(title)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.horizontal, SettingsMetrics.inset)
            .accessibilityAddTraits(.isHeader)
    }
}

struct SettingsRows<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) { content }
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

extension EnvironmentValues {
    @Entry var settingsSummaryBelow = false
}

struct SettingsWideSummaryKey: PreferenceKey {
    static let defaultValue = false

    static func reduce(value: inout Bool, nextValue: () -> Bool) {
        value = value || nextValue()
    }
}

struct SettingsFoldAction {
    let label: String
    /// Nil: the action opens the fold.
    var run: (() -> Void)?
}

struct SettingsFold<Content: View>: View {
    let page: SettingsPage
    let title: String
    let summary: String
    var forced = false
    /// The name under which the fold keeps its state, when the title is a value.
    var name: String?
    /// The summary comes straight after the title.
    var leads = false
    var openSummary: String?
    var action: ((_ open: Bool) -> SettingsFoldAction?)?
    @ViewBuilder let content: Content

    @State private var hovering = false
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.settingsSummaryBelow) private var below
    @Environment(\.theme) private var theme

    private var key: String { SettingsNavigator.fold(page, name ?? title) }
    private var open: Bool { forced || navigator.open.contains(key) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 0) {
                header.settingsControl("fold", radius: theme.radius.m, run: toggle)
                if let action = action?(open) {
                    SettingsButton(label: action.label, kind: .ghost, last: true, action: action.run ?? toggle)
                        .padding(.trailing, SettingsMetrics.inset)
                }
            }
                .environment(\.settingsRow, "fold/\(key)")
                .transformPreference(SettingsPageRowsKey.self) { $0.rows.insert("fold/\(key)", at: 0) }
                .id("fold/\(key)")
                .padding(.vertical, -theme.spacing.m)
            if open {
                VStack(alignment: .leading, spacing: 0) { content }
                    .padding(.top, theme.spacing.s)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .preference(key: SettingsWideSummaryKey.self, value: wide)
    }

    private var header: some View {
        Button(action: toggle) {
            Group {
                if open {
                    HStack(spacing: SettingsMetrics.inset) {
                        heading
                        if !leads { Spacer(minLength: 0) }
                        if let openSummary { summaryText(openSummary).fixedSize() }
                        if leads { Spacer(minLength: 0) }
                    }
                } else if below {
                    stackedHeading
                } else {
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: SettingsMetrics.inset) {
                            heading.fixedSize()
                            if !leads { Spacer(minLength: 0) }
                            summaryText(summary).fixedSize()
                            if leads { Spacer(minLength: 0) }
                        }
                        stackedHeading
                    }
                }
            }
            .padding(.horizontal, SettingsMetrics.inset)
            .padding(.vertical, below && !open ? theme.spacing.m : 0)
            .frame(maxWidth: .infinity, minHeight: theme.uiSize * 3, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .accessibilityLabel(title)
        .accessibilityValue(open ? "open" : summary)
        .testNode("settings.fold.\(key)", role: "button", label: open ? "\(title) · open" : "\(title) · \(summary)")
    }

    /// A title that is a device name (`name` stands for it) may shorten; Clubmate's own titles are whole.
    private var heading: some View {
        Text(title)
            .font(open ? theme.strong : theme.ui)
            .foregroundStyle(theme.foreground)
            .lineLimit(1)
            .fixedSize(horizontal: name == nil, vertical: false)
            .overlay(alignment: .leading) {
                Image(systemName: open ? "chevron.down" : "chevron.right")
                    .font(.system(size: max(8, theme.uiSize - 3), weight: .semibold))
                    .foregroundStyle(hovering ? theme.foreground : theme.muted)
                    .frame(width: SettingsMetrics.inset)
                    .offset(x: -SettingsMetrics.inset - theme.spacing.s)
            }
    }

    private var stackedHeading: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            heading
            summaryText(summary).wholeText()
        }
    }

    private func summaryText(_ summary: String) -> some View {
        Text(summary)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .multilineTextAlignment(.leading)
            .help(summary)
    }

    private var wide: Bool {
        let width = { (text: String, font: NSFont) in (text as NSString).size(withAttributes: [.font: font]).width }
        let needed = width(title, theme.nsFont(size: theme.uiSize, bold: true)) + width(summary, theme.nsFont(size: theme.uiSize - 1, bold: false)) + SettingsMetrics.inset * 3
        return needed > SettingsMetrics.width(theme)
    }

    private func toggle() {
        guard !forced else { return }
        navigator.toggle(key)
    }
}

struct SettingsCaption: View {
    let segments: [SettingsText]
    var dot: Color?
    var tone: Color?

    @Environment(\.theme) private var theme

    init(_ text: String, tone: Color? = nil) {
        segments = [SettingsText(text)]
        self.tone = tone
    }

    init(_ segments: [SettingsText], dot: Color? = nil) {
        self.segments = segments
        self.dot = dot
    }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            if let dot {
                Circle().fill(dot).frame(width: 7, height: 7)
            }
            words
                .font(theme.uiSmall)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var words: Text {
        segments.enumerated().reduce(Text(verbatim: "")) { text, item in
            let segment = Text(item.element.text).foregroundStyle(tone ?? theme.tone(item.element.tone) ?? theme.muted)
            return item.offset == 0 ? segment : Text("\(text) \(segment)")
        }
    }
}

private enum SettingsRowPart: Int, LayoutValueKey {
    case title
    case control
    case below

    static let defaultValue = SettingsRowPart.below
}

private struct SettingsRowLayout: Layout {
    let gap: CGFloat
    let line: CGFloat
    let cut: Bool

    struct Placement {
        var frames: [CGRect] = []
        var size = CGSize.zero
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        place(subviews, width: proposal.width).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let placement = place(subviews, width: bounds.width)
        for (subview, frame) in zip(subviews, placement.frames) {
            subview.place(at: CGPoint(x: bounds.minX + frame.minX, y: bounds.minY + frame.minY), proposal: ProposedViewSize(frame.size))
        }
    }

    private func place(_ subviews: Subviews, width: CGFloat?) -> Placement {
        let part = { (part: SettingsRowPart) in subviews.first { $0[SettingsRowPart.self] == part } }
        let title = part(.title)?.sizeThatFits(.unspecified) ?? .zero
        let control = part(.control)?.sizeThatFits(.unspecified) ?? .zero
        let width = width ?? title.width + (control.width > 0 ? gap + control.width : 0)
        let fits = cut || control.width == 0 || title.width == 0 || title.width + gap + control.width <= width
        var placement = Placement()
        var y: CGFloat = 0
        let room = cut ? max(0, width - gap - control.width) : width
        let titleSize = title.width > room ? part(.title)?.sizeThatFits(ProposedViewSize(width: room, height: nil)) ?? title : title
        let controlSize = CGSize(width: min(control.width, width), height: control.height)
        let row = max(line, titleSize.height, fits ? controlSize.height : 0)
        for subview in subviews {
            switch subview[SettingsRowPart.self] {
            case .title:
                placement.frames.append(CGRect(origin: CGPoint(x: 0, y: (row - titleSize.height) / 2), size: titleSize))
            case .control:
                let origin = fits ? CGPoint(x: title.width == 0 ? 0 : width - controlSize.width, y: (row - controlSize.height) / 2) : CGPoint(x: 0, y: row + 2)
                placement.frames.append(CGRect(origin: origin, size: controlSize))
                y = fits ? row : row + 2 + controlSize.height + 2
            case .below:
                let height = subview.sizeThatFits(ProposedViewSize(width: width, height: nil)).height
                y = max(y, row) + (height > 0 ? 3 : 0)
                placement.frames.append(CGRect(x: 0, y: y, width: width, height: height))
                y += height
            }
        }
        placement.size = CGSize(width: width, height: max(y, row))
        return placement
    }
}

struct SettingsLabelRow<Icon: View, Control: View, Below: View>: View {
    let anchor: String
    let title: String
    var caption: [SettingsText] = []
    var dot: Color?
    var indent: CGFloat = 0
    var tight = false
    var cut = false
    @ViewBuilder let icon: Icon
    @ViewBuilder let control: Control
    @ViewBuilder let below: Below

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        SettingsRowLayout(gap: SettingsMetrics.inset, line: theme.control, cut: cut) {
            HStack(spacing: theme.spacing.l) {
                icon
                if !title.isEmpty {
                    Text(title)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .lineLimit(cut ? 1 : nil)
                        .truncationMode(.label)
                        .help(cut ? title : "")
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .layoutValue(key: SettingsRowPart.self, value: .title)
            HStack(spacing: theme.spacing.l) {
                if navigator.returnRuns, navigator.focus?.row == anchor { KeyCapLabel(label: "↩") }
                control
            }
            .layoutValue(key: SettingsRowPart.self, value: .control)
            if caption.contains(where: { !$0.text.isEmpty }) {
                SettingsCaption(caption, dot: dot)
            }
            below
        }
        .padding(.leading, indent)
        .padding(.horizontal, SettingsMetrics.inset)
        .padding(.vertical, tight ? theme.spacing.m : theme.spacing.l)
        .frame(maxWidth: .infinity, alignment: .leading)
        .settingsRowAnchor(anchor, title: title)
    }
}

extension SettingsLabelRow where Icon == EmptyView, Below == EmptyView {
    init(anchor: String, title: String, caption: String = "", @ViewBuilder control: () -> Control) {
        self.init(anchor: anchor, title: title, caption: [SettingsText(caption)], icon: { EmptyView() }, control: control, below: { EmptyView() })
    }
}

struct SettingsSwitch: View {
    let title: String
    let isOn: Bool
    var safe = true
    let set: (Bool) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        Toggle(title, isOn: Binding { isOn } set: { set($0) })
            .toggleStyle(.switch)
            .controlSize(.mini)
            .tint(theme.accent)
            .labelsHidden()
            .focusable(false)
            .help(title)
            .settingsControl("switch", safe: safe, radius: theme.radius.l) { set(!isOn) }
            .testNode("settings.switch.\(title)", role: "switch", label: isOn ? "on" : "off")
    }
}

struct SettingsButtonStyle: ButtonStyle {
    enum Kind {
        case secondary
        case ghost
        case primary
        case danger
    }

    var kind = Kind.secondary

    static func inset(_ theme: Theme) -> CGFloat { theme.spacing.l + theme.spacing.xs }

    func makeBody(configuration: Configuration) -> some View {
        SettingsButtonBody(kind: kind, pressed: configuration.isPressed, label: configuration.label)
    }
}

struct SettingsButton: View {
    let label: String
    var icon: String?
    var kind = SettingsButtonStyle.Kind.secondary
    var safe = true
    var last = false
    var titled = true
    let action: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.m) {
                if let icon { Image(systemName: SymbolName.resolve(icon)) }
                if titled { Text(label).lineLimit(1) }
            }
        }
        .buttonStyle(SettingsButtonStyle(kind: kind))
        .focusable(false)
        .settingsControl(label, safe: safe, run: action)
        .testNode("settings.button.\(label)", role: "button", label: label)
        .padding(.trailing, last ? -SettingsButtonStyle.inset(theme) : 0)
    }
}

private struct SettingsButtonBody<Label: View>: View {
    let kind: SettingsButtonStyle.Kind
    let pressed: Bool
    let label: Label

    @State private var hovering = false
    @Environment(\.isEnabled) private var enabled
    @Environment(\.theme) private var theme

    var body: some View {
        label
            .font(theme.ui)
            .lineLimit(1)
            .foregroundStyle(ink)
            .padding(.horizontal, SettingsButtonStyle.inset(theme))
            .frame(height: theme.control)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(fill))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(stroke, lineWidth: 1))
            .contentShape(Rectangle())
            .opacity(enabled ? 1 : 0.5)
            .onHover { hovering = $0 }
            .fixedSize()
    }

    private var ink: Color {
        switch kind {
        case .primary: theme.onAccent
        case .danger: theme.dangerInk
        case .secondary: theme.foreground
        case .ghost: theme.text2
        }
    }

    private var stroke: Color {
        switch kind {
        case .secondary: theme.borderStrong
        case .danger: theme.toneBorder(theme.dangerInk)
        case .ghost, .primary: .clear
        }
    }

    private var fill: Color {
        let active = enabled && (pressed || hovering)
        switch kind {
        case .primary: return theme.accent.opacity(active ? 0.85 : 1)
        case .ghost: return active ? (pressed ? theme.pressed : theme.hover) : .clear
        case .secondary: return active ? theme.pressed : theme.surface2
        case .danger: return active ? theme.toneBg(theme.dangerInk) : .clear
        }
    }
}

enum SettingsMenuEntry {
    case option(String, on: Bool, pick: () -> Void)
    case divider
    case submenu(String, [SettingsMenuEntry])

    @MainActor
    static func menu(_ entries: [SettingsMenuEntry]) -> NSMenu {
        let menu = NSMenu()
        for entry in entries {
            switch entry {
            case .option(let title, let on, let pick):
                let item = SelectMenuItem(title: title, pick: pick)
                item.state = on ? .on : .off
                menu.addItem(item)
            case .divider:
                menu.addItem(.separator())
            case .submenu(let title, let entries):
                let item = NSMenuItem(title: title, action: nil, keyEquivalent: "")
                item.submenu = Self.menu(entries)
                menu.addItem(item)
            }
        }
        return menu
    }
}

struct SettingsMenuButton: View {
    let name: String
    let text: String
    let entries: () -> [SettingsMenuEntry]

    @State private var anchor = SelectMenuAnchor()
    @State private var hovering = false
    @Environment(\.isEnabled) private var enabled
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: open) {
            HStack(spacing: theme.spacing.l) {
                Text(text)
                    .lineLimit(1)
                    .truncationMode(.label)
                Image(systemName: "chevron.down")
                    .font(.system(size: max(8, theme.uiSize - 3), weight: .semibold))
                    .foregroundStyle(theme.muted)
            }
            .font(theme.ui)
            .foregroundStyle(theme.foreground)
            .padding(.leading, theme.spacing.l + 1)
            .padding(.trailing, theme.spacing.m)
            .frame(height: theme.control)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering && enabled ? theme.pressed : theme.surface2))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong, lineWidth: 1))
            .contentShape(Rectangle())
            .opacity(enabled ? 1 : 0.5)
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .background(SelectMenuAnchorView(anchor: anchor))
        .help(text)
        .accessibilityLabel(name)
        .accessibilityValue(text)
        .accessibilityAddTraits(.isButton)
        .settingsControl(name, run: open)
        .testNode("settings.menu.\(name)", role: "menu", label: text)
    }

    private func open() {
        guard let view = anchor.view else { return }
        let menu = SettingsMenuEntry.menu(entries())
        let current = menu.items.first { $0.state == .on }
        DispatchQueue.main.async {
            menu.popUp(positioning: current, at: NSPoint(x: 0, y: view.isFlipped ? 0 : view.bounds.height), in: view)
        }
    }
}

struct SettingsPicker<Value: Hashable>: View {
    let title: String
    let selection: Value
    let options: [(value: Value, label: String)]
    let set: (Value) -> Void

    var body: some View {
        SettingsMenuButton(name: title, text: options.first { $0.value == selection }?.label ?? "") {
            options.map { option in .option(option.label, on: option.value == selection) { set(option.value) } }
        }
    }
}

struct SettingsStepper: View {
    let title: String
    let value: Double
    let range: ClosedRange<Double>
    let set: (Double) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: 0) {
            step("minus", by: -1, help: "Smaller")
            Rectangle().fill(theme.border).frame(width: 1)
            Text(settingsPoints(value))
                .font(theme.ui.monospacedDigit())
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .frame(minWidth: theme.uiSize * 4.4)
            Rectangle().fill(theme.border).frame(width: 1)
            step("plus", by: 1, help: "Larger")
        }
        .frame(height: theme.control)
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.background))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong, lineWidth: 1))
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.m))
        .fixedSize()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(title)
        .accessibilityValue(settingsPoints(value))
        .accessibilityAdjustableAction { direction in
            switch direction {
            case .increment: change(1)
            case .decrement: change(-1)
            @unknown default: break
            }
        }
        .settingsControl(title, adjust: { change(Double(-$0)) }, run: nil)
    }

    private func step(_ symbol: String, by delta: Double, help: String) -> some View {
        Button { change(delta) } label: {
            Image(systemName: symbol)
                .font(.system(size: max(8, theme.uiSize - 3), weight: .semibold))
                .foregroundStyle(range.contains(value + delta) ? theme.text2 : theme.faint)
                .frame(width: theme.control, height: theme.control)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .disabled(!range.contains(value + delta))
        .help("\(help) \(title.lowercased())")
    }

    private func change(_ delta: Double) {
        guard range.contains(value + delta) else { return }
        set(value + delta)
    }
}

struct SegmentedChoice<Value: Hashable>: View {
    let title: String
    let selection: Value
    let options: [(value: Value, label: String)]
    let set: (Value) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: 2) {
            ForEach(options, id: \.value) { option in
                Button { if option.value != selection { set(option.value) } } label: {
                    Text(option.label)
                        .font(theme.ui)
                        .foregroundStyle(option.value == selection ? theme.foreground : theme.text2)
                        .lineLimit(1)
                        .padding(.horizontal, theme.spacing.l + 1)
                        .frame(height: theme.control - 6)
                        .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(option.value == selection ? theme.selected : .clear))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .focusable(false)
                .accessibilityAddTraits(option.value == selection ? .isSelected : [])
            }
        }
        .padding(2)
        .frame(height: theme.control)
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.background))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong, lineWidth: 1))
        .fixedSize()
        .accessibilityElement(children: .contain)
        .accessibilityLabel(title)
    }
}

extension SegmentedChoice {
    /// The option that many places after the picked one.
    func step(_ delta: Int, wraps: Bool = false) {
        guard let index = options.firstIndex(where: { $0.value == selection }) else { return }
        let next = wraps ? (index + delta) % options.count : index + delta
        if options.indices.contains(next), options[next].value != selection { set(options[next].value) }
    }
}

struct SettingsSegmented<Value: Hashable>: View {
    let title: String
    let selection: Value
    let options: [(value: Value, label: String)]
    let set: (Value) -> Void

    var body: some View {
        let choice = SegmentedChoice(title: title, selection: selection, options: options, set: set)
        choice
            .settingsControl(title, adjust: { choice.step($0) }, run: { choice.step(1, wraps: true) })
            .testNode("settings.segmented.\(title)", role: "segmented", label: options.first { $0.value == selection }?.label ?? "")
    }
}

struct SettingsTextField: View {
    let title: String
    @Binding var text: String
    var prompt = ""
    var icon: String?
    var secure = false
    var width: CGFloat = 240
    var takesFocus = false
    var submit: () -> Void = {}
    var left: () -> Void = {}

    @FocusState private var focused: Bool
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.settingsRow) private var row
    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            if let icon { Image(systemName: icon).foregroundStyle(theme.muted).accessibilityHidden(true) }
            field
                .textFieldStyle(.plain)
                .foregroundStyle(theme.foreground)
                .focused($focused)
        }
            .font(theme.ui)
            .padding(.horizontal, theme.spacing.l)
            .frame(minWidth: 120, idealWidth: width, maxWidth: width)
            .frame(height: theme.control)
            .fieldChrome(focused: focused)
            .onSubmit(submit)
            .onChange(of: focused) { _, now in
                if now {
                    navigator.fieldTook(row: row, control: title)
                } else {
                    navigator.fieldFocused = false
                    left()
                }
            }
            .onAppear { if takesFocus { focused = true } }
            .onDisappear { if focused { navigator.fieldFocused = false } }
            .settingsControl(title) { focused = true }
            .testNode("settings.field.\(title)", role: "field", label: secure ? "\(text.count) characters" : text)
    }

    @ViewBuilder private var field: some View {
        let prompt = Text(prompt).foregroundStyle(theme.faint)
        if secure {
            SecureField(title, text: $text, prompt: prompt)
        } else {
            TextField(title, text: $text, prompt: prompt)
        }
    }
}

struct SettingsLinks: View {
    struct Link {
        let icon: String
        let title: String
        let open: @MainActor (SettingsNavigator) -> Void

        static func setting(_ icon: String, _ title: String, _ setting: NativeSetting) -> Link {
            Link(icon: icon, title: title) { $0.show(setting) }
        }

        static func shortcuts(_ title: String, matching text: String) -> Link {
            Link(icon: "command", title: title) { $0.showShortcuts(matching: text) }
        }
    }

    let links: [Link]

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.uiSize * 11 / 6) {
            ForEach(links, id: \.title) { link in
                Button { link.open(navigator) } label: {
                    HStack(spacing: theme.spacing.m) {
                        Image(systemName: link.icon).foregroundStyle(theme.muted)
                        Text(link.title).underline(color: theme.borderStrong)
                    }
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .focusable(false)
                .settingsControl(link.title) { link.open(navigator) }
                .testNode("settings.link.\(link.title)", role: "button", label: link.title)
            }
        }
        .padding(.horizontal, SettingsMetrics.inset)
        .padding(.vertical, theme.spacing.s)
        .settingsRowAnchor("links", title: "Links")
        .padding(.top, theme.spacing.l)
    }
}

func settingsPoints(_ size: Double) -> String {
    "\(size.formatted()) pt"
}
