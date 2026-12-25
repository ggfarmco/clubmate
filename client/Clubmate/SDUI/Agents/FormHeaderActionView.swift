import AppKit
import SwiftUI

import ClubmateKit

struct FormHeader {
    let action: FormHeaderAction
    let form: SDUINode
}

extension EnvironmentValues {
    @Entry var formHeader: FormHeader?
}

struct FormHeaderActionView: View {
    let header: FormHeader

    @State private var hovering = false
    @State private var busy = false
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.formCompact) private var narrow
    @Environment(\.formHeaderKeyed) private var keyed
    @Environment(\.sduiReading) private var reading
    @Environment(\.chatKeys) private var chatKeys
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.theme) private var theme

    private var action: FormHeaderAction { header.action }

    private var quiet: Bool {
        reading && chatKeys?.held == true || form.map { drafts?.formTyping.elsewhere(than: $0.key) == true } ?? false
    }

    private var tooltip: String {
        action.tooltip(answered: FormHeaderAction.answered(in: header.form, values: form?.values ?? [:]))
    }

    var body: some View {
        Button(action: press) {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: SymbolName.resolve(action.glyph))
                if !narrow {
                    Text(action.label).lineLimit(1)
                    if let hint = action.combo?.label, !quietKeys { KeyCapLabel(label: hint) }
                }
            }
            .font(theme.ui)
            .foregroundStyle(hovering ? theme.foreground : theme.text2)
            .padding(.horizontal, theme.spacing.m)
            .frame(height: theme.rowHeight)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(busy)
        .onHover { hovering = $0 }
        .help(tooltip)
        .accessibilityLabel(action.label)
        .accessibilityHint(tooltip)
        .keyMonitor(active: keyed && !busy && !quiet && action.combo != nil, claims: claim, handle: handle)
    }

    private func claim(_ event: NSEvent) -> KeyClaim? {
        action.combo?.fires(on: event) == true ? .docked : nil
    }

    private func handle(_ event: NSEvent) -> Bool {
        guard action.combo?.fires(on: event) == true else { return false }
        press()
        return true
    }

    private func press() {
        guard !busy else { return }
        busy = true
        let values = UIForm.collect(form?.values ?? [:], in: header.form)
        form?.sent()
        dispatch(header.form, .named(action.action, values)) { ok in
            form?.answered()
            if !ok { busy = false }
        }
    }
}

struct TimedTextView: View {
    let node: SDUINode

    var body: some View {
        let since = node.props["timer"]?.objectValue?["since"]?.numberValue ?? 0
        TimelineView(.periodic(from: .now, by: 1)) { context in
            var shown = node
            if shown.string("tone") == nil, let tone = node.props["timer"]?.objectValue?["tone"] { shown.props["tone"] = tone }
            shown.props["text"] = .string((node.string("text") ?? "") + " · " + ElapsedClock.text(since: since, now: context.date))
            return TextNodeView(node: shown)
        }
    }
}
