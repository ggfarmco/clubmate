import AppKit
import SwiftUI

import ClubmateKit

/// The names after `@` over a text field. `MentionPick` decides what it shows; the field keeps the keyboard.
struct MentionPicker: ViewModifier {
    let mentions: [SDUIMention]
    let id: String
    let focused: Bool
    let text: String
    @Binding var pick: MentionPick

    @State private var frame = CGRect.zero
    @Environment(\.theme) private var theme

    private var shown: MentionList? { focused ? pick.list : nil }

    func body(content: Content) -> some View {
        if mentions.isEmpty {
            content
        } else {
            content
                .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { frame = $0 }
                .background {
                    MentionPanel(frame: frame, content: shown.map { list in
                        AnyView(MentionRows(list: list, cursor: pick.cursor, id: id, take: take).environment(\.theme, theme))
                    })
                }
                .keyMonitor(active: shown != nil, claims: { Self.key($0) == nil ? nil : .typed }, handle: press)
                .onReceive(NotificationCenter.default.publisher(for: NSTextView.didChangeSelectionNotification)) { note in
                    guard pick.list != nil, let editor = note.object as? NSTextView, editor.isFieldEditor, editor === editor.window?.firstResponder else { return }
                    pick.moved(to: editor.selectedRange().upperBound)
                }
                .onChange(of: focused) { _, on in
                    if !on { pick = MentionPick() }
                }
                .onChange(of: shown == nil ? nil : pick.picked) { _, row in
                    guard let row, let window = NSApp.mainWindow else { return }
                    NSAccessibility.post(element: window, notification: .announcementRequested, userInfo: [.announcement: row.spoken, .priority: NSAccessibilityPriorityLevel.high.rawValue])
                }
        }
    }

    private enum Key { case up, down, take, close }

    private static func key(_ event: NSEvent) -> Key? {
        guard event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty,
              (event.window?.firstResponder as? NSTextInputClient)?.hasMarkedText() != true else { return nil }
        return switch event.keyCode {
        case 126: .up
        case 125: .down
        case 36, 76: .take
        case 53: .close
        default: nil
        }
    }

    private func press(_ event: NSEvent) -> Bool {
        switch Self.key(event) {
        case .up: pick.step(-1)
        case .down: pick.step(1)
        case .take: pick.picked.map(take)
        case .close: pick.close()
        case nil: return false
        }
        return true
    }

    private func take(_ mention: SDUIMention) {
        guard let list = pick.list, let editor = FieldCaret.editor(of: text) else { return }
        let edit = list.edit(mention, in: text)
        pick.close()
        editor.insertText(edit.text, replacementRange: NSRange(location: edit.range.lowerBound, length: edit.range.count))
    }
}

private struct MentionRows: View {
    let list: MentionList
    let cursor: Int
    let id: String
    let take: (SDUIMention) -> Void

    @State private var height: CGFloat = 0
    @Environment(\.theme) private var theme

    static let width: CGFloat = 306
    private static let maxHeight: CGFloat = 240

    var body: some View {
        let picked = list.rows[cursor].id
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(list.groups) { group in
                        Text(group.title)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                            .padding(.horizontal, theme.gutter)
                            .frame(height: theme.rowHeight)
                            .accessibilityAddTraits(.isHeader)
                        ForEach(group.rows) { row($0, picked: $0.id == picked) }
                    }
                }
                .padding(theme.spacing.s)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .onChange(of: picked) { _, id in proxy.scrollTo(id) }
        }
        .frame(width: Self.width, height: min(height, Self.maxHeight))
        .background(theme.surface3)
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).strokeBorder(theme.borderStrong, lineWidth: 1))
        .testNode(id + "/mentions", role: "list")
    }

    private func row(_ mention: SDUIMention, picked: Bool) -> some View {
        Button { take(mention) } label: {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                Image(systemName: mention.isPerson ? "person" : "sparkles")
                    .foregroundStyle(theme.text2)
                    .frame(width: theme.uiSize + 2)
                VStack(alignment: .leading, spacing: 1) {
                    HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                        Text(mention.title)
                            .foregroundStyle(theme.foreground)
                            .truncationMode(.tail)
                            .layoutPriority(mention.isPerson ? 0 : 1)
                        if let note = mention.note {
                            Text(note)
                                .foregroundStyle(picked && mention.isPerson ? theme.accentInk : theme.muted)
                                .truncationMode(.tail)
                        }
                    }
                    if let about = mention.about {
                        Text(about)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                            .truncationMode(.tail)
                    }
                }
                Spacer(minLength: 0)
            }
            .font(theme.ui)
            .lineLimit(1)
            .padding(.horizontal, theme.gutter)
            .frame(minHeight: mention.about == nil ? theme.rowHeight + 2 : theme.rowHeight2)
            .rowHighlight(picked ? theme.selected : .clear, bar: picked ? theme.accent : nil, text: theme.gutter)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .help(mention.spoken)
        .accessibilityLabel(mention.spoken)
        .accessibilityAddTraits(picked ? .isSelected : [])
        .id(mention.id)
        .testNode(id + "/mentions#" + mention.handle, role: "row", label: mention.spoken + (picked ? " · selected" : ""))
    }
}

/// A panel of its own: a scroll view or a dock around the field would cut an overlay.
private struct MentionPanel: NSViewRepresentable {
    let frame: CGRect
    let content: AnyView?

    func makeNSView(context: Context) -> MentionPanelAnchor { MentionPanelAnchor() }

    func updateNSView(_ view: MentionPanelAnchor, context: Context) { view.show(content) }

    static func dismantleNSView(_ view: MentionPanelAnchor, coordinator: ()) { view.show(nil) }
}

private final class MentionPanelAnchor: NSView {
    private static let gap: CGFloat = 4
    private var panel: BubblePanel?
    private var host: NSHostingView<AnyView>?

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func viewWillMove(toWindow window: NSWindow?) {
        super.viewWillMove(toWindow: window)
        if window == nil { show(nil) }
    }

    func show(_ content: AnyView?) {
        guard let content, window != nil else {
            panel?.close()
            (panel, host) = (nil, nil)
            return
        }
        if let host {
            host.rootView = content
        } else {
            let host = NSHostingView(rootView: content)
            host.sizingOptions = [.intrinsicContentSize]
            let panel = BubblePanel()
            panel.contentView = host
            (self.host, self.panel) = (host, panel)
        }
        // The rows measure themselves first.
        DispatchQueue.main.async { [weak self] in self?.place() }
    }

    private func place() {
        guard let window, let host, let panel else { return }
        let field = window.convertToScreen(convert(bounds, to: nil))
        let screen = window.screen?.visibleFrame ?? window.frame
        panel.place(BubblePanel.frame(host.fittingSize, by: field, in: screen, gap: Self.gap), over: window)
    }
}
