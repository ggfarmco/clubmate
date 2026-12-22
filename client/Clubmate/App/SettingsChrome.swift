import SwiftUI

import ClubmateKit

enum SettingsMetrics {
    static let window = CGSize(width: 800, height: 600)
    static let sidebar: CGFloat = 200
    static let header: CGFloat = 38
    static let labelColumn: CGFloat = 152
    static let labelGap: CGFloat = 16
    static let rowGap: CGFloat = 12
    static let groupGap: CGFloat = 24
    static let sectionGap: CGFloat = 8
    static let captionGap: CGFloat = 3
    static let page = EdgeInsets(top: 18, leading: 20, bottom: 20, trailing: 20)
}

struct SettingsPageHeader<Icon: View, Trailing: View>: View {
    let title: String
    var caption: String?
    var help: String?
    @ViewBuilder let icon: Icon
    @ViewBuilder let trailing: Trailing

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.l) {
            icon
                .frame(width: 16, height: 16)
            Text(title)
                .font(theme.title)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.label)
                .help(help ?? title)
                .layoutPriority(1)
            if let caption, !caption.isEmpty {
                Text(caption)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            trailing
        }
        .padding(.leading, 20)
        .padding(.trailing, 14)
        .frame(height: SettingsMetrics.header)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottom) {
            Rectangle().fill(theme.border).frame(height: 1)
        }
    }
}

extension SettingsPageHeader where Trailing == EmptyView {
    init(title: String, caption: String? = nil, help: String? = nil, @ViewBuilder icon: () -> Icon) {
        self.init(title: title, caption: caption, help: help, icon: icon) { EmptyView() }
    }
}

struct SettingsPageBody<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: SettingsMetrics.groupGap) {
                    content
                }
                .padding(SettingsMetrics.page)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollIndicators(.automatic)
            .environment(\.scrollProxy, proxy)
        }
    }
}

struct SettingsGroup<Content: View>: View {
    var title: String?
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: SettingsMetrics.sectionGap) {
            if let title {
                SettingsSectionLabel(title)
            }
            VStack(alignment: .leading, spacing: SettingsMetrics.rowGap) {
                content
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct SettingsSectionLabel: View {
    let text: String

    @Environment(\.theme) private var theme

    init(_ text: String) {
        self.text = text
    }

    var body: some View {
        Text(text)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .lineLimit(1)
    }
}

struct SettingsCaption: View {
    let text: String
    var tone: Color?

    @Environment(\.theme) private var theme

    init(_ text: String, tone: Color? = nil) {
        self.text = text
        self.tone = tone
    }

    var body: some View {
        Text(text)
            .font(theme.uiSmall)
            .foregroundStyle(tone ?? theme.muted)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct SettingsLabelRow<Control: View>: View {
    let title: String
    var detail = ""
    @ViewBuilder let control: Control

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .top, spacing: SettingsMetrics.labelGap) {
            Text(title)
                .font(theme.ui)
                .foregroundStyle(theme.text2)
                .lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
                .help(title)
                .frame(width: SettingsMetrics.labelColumn, alignment: .leading)
                .frame(minHeight: theme.control)
            VStack(alignment: .leading, spacing: SettingsMetrics.captionGap) {
                HStack(spacing: theme.spacing.l) {
                    control
                }
                .frame(minHeight: theme.control, alignment: .leading)
                if !detail.isEmpty {
                    SettingsCaption(detail)
                }
            }
            .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct SettingsSwitch: View {
    let title: String
    @Binding var isOn: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        Toggle(title, isOn: $isOn)
            .toggleStyle(.switch)
            .controlSize(.mini)
            .tint(theme.accent)
            .labelsHidden()
            .help(title)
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

    func makeBody(configuration: Configuration) -> some View {
        SettingsButtonBody(kind: kind, pressed: configuration.isPressed, label: configuration.label)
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
            .padding(.horizontal, theme.spacing.l)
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
        case .secondary, .ghost: theme.foreground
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

struct SettingsMenuLabel: View {
    let text: String

    @Environment(\.theme) private var theme

    var body: some View {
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
        .padding(.horizontal, theme.spacing.l)
        .frame(height: theme.control)
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.surface2))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong, lineWidth: 1))
        .contentShape(Rectangle())
        .help(text)
    }
}

extension View {
    func settingsMenu() -> some View {
        menuStyle(.button)
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .fixedSize()
    }
}

struct SettingsPicker<Value: Hashable>: View {
    let title: String
    @Binding var selection: Value
    let options: [(value: Value, label: String)]

    var body: some View {
        Menu {
            Picker(title, selection: $selection) {
                ForEach(options, id: \.value) { option in
                    Text(option.label).tag(option.value)
                }
            }
            .pickerStyle(.inline)
            .labelsHidden()
        } label: {
            SettingsMenuLabel(text: options.first { $0.value == selection }?.label ?? "")
        }
        .settingsMenu()
        .accessibilityLabel(title)
    }
}

struct SettingsStepperControl: View {
    let title: String
    @Binding var value: Double
    let range: ClosedRange<Double>
    var text: String?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: 0) {
            step("minus", by: -1, help: "Smaller")
            Rectangle().fill(theme.borderStrong).frame(width: 1)
            Text(text ?? settingsPoints(value))
                .font(theme.ui.monospacedDigit())
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .padding(.horizontal, theme.spacing.l)
            Rectangle().fill(theme.borderStrong).frame(width: 1)
            step("plus", by: 1, help: "Larger")
        }
        .frame(height: theme.control)
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.surface2))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong, lineWidth: 1))
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.m))
        .fixedSize()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(title)
        .accessibilityValue(text ?? settingsPoints(value))
        .accessibilityAdjustableAction { direction in
            switch direction {
            case .increment: change(1)
            case .decrement: change(-1)
            @unknown default: break
            }
        }
    }

    private func step(_ symbol: String, by delta: Double, help: String) -> some View {
        Button { change(delta) } label: {
            Image(systemName: symbol)
                .font(.system(size: max(8, theme.uiSize - 3), weight: .semibold))
                .foregroundStyle(canStep(delta) ? theme.foreground : theme.faint)
                .frame(width: theme.control, height: theme.control)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!canStep(delta))
        .help("\(help) \(title.lowercased())")
    }

    private func canStep(_ delta: Double) -> Bool {
        range.contains(value + delta)
    }

    private func change(_ delta: Double) {
        guard canStep(delta) else { return }
        value += delta
    }
}

struct SettingsSegmented<Value: Hashable>: View {
    let title: String
    @Binding var selection: Value
    let options: [(value: Value, label: String)]

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: 2) {
            ForEach(options, id: \.value) { option in
                Button { selection = option.value } label: {
                    Text(option.label)
                        .font(theme.ui)
                        .foregroundStyle(option.value == selection ? theme.foreground : theme.text2)
                        .lineLimit(1)
                        .padding(.horizontal, theme.spacing.l + 2)
                        .frame(height: theme.control - 6)
                        .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(option.value == selection ? theme.selected : .clear))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(option.value == selection ? .isSelected : [])
            }
        }
        .padding(2)
        .frame(height: theme.control)
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.borderStrong, lineWidth: 1))
        .fixedSize()
        .accessibilityElement(children: .contain)
        .accessibilityLabel(title)
    }
}

struct SettingsTextField: View {
    let title: String
    @Binding var text: String
    var prompt = ""
    var width: CGFloat = 240
    var commit: () -> Void = {}

    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme

    var body: some View {
        TextField(title, text: $text, prompt: Text(prompt).foregroundStyle(theme.faint))
            .textFieldStyle(.plain)
            .font(theme.ui)
            .foregroundStyle(theme.foreground)
            .focused($focused)
            .padding(.horizontal, theme.spacing.l)
            .frame(width: width, height: theme.control)
            .fieldChrome(focused: focused)
            .onSubmit(commit)
            .onChange(of: focused) { _, now in if !now { commit() } }
    }
}
