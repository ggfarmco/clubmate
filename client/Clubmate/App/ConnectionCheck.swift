import SwiftUI

import ClubmateClient
import ClubmateKit

@MainActor
@Observable
final class LinkPanelModel {
    enum Kind {
        case check
        case queue
        /// It stands over its button in the status bar.
        case limits
    }

    static let check = "Check connection"
    static let icon = "stethoscope"

    private(set) var shown: (kind: Kind, window: String)?
    private(set) var entry: String?
    /// What to say under a queued action. It is here, since a question closes the panel and opens a new one.
    var notes: [String: String] = [:]

    func show(_ kind: Kind, entry: String? = nil, in window: String) {
        shown = (kind, window)
        self.entry = entry
    }

    func kind(in window: String) -> Kind? {
        shown.flatMap { $0.window == window ? $0.kind : nil }
    }

    func close() {
        shown = nil
        notes = [:]
    }
}

struct LinkPanelAnchor: View {
    let windowID: String

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private var model: LinkPanelModel { app.linkPanel }

    var body: some View {
        Color.clear
            .frame(height: DockModel.height)
            .allowsHitTesting(false)
            .popover(isPresented: presented, arrowEdge: .top) {
                panel
                    .environment(app)
                    .environment(\.theme, theme)
                    .glassPopover(theme.surface3)
            }
            .testPresenter("check", binding(.check))
            .testPresenter("queue", binding(.queue))
    }

    @ViewBuilder private var panel: some View {
        switch model.kind(in: windowID) {
        case .check: ConnectionPanel(windowID: windowID)
        case .queue: QueuePanel(windowID: windowID)
        case .limits, nil: EmptyView()
        }
    }

    private var presented: Binding<Bool> {
        Binding { [.check, .queue].contains(model.kind(in: windowID)) } set: { shown in
            if !shown, [.check, .queue].contains(model.kind(in: windowID)) { model.close() }
        }
    }

    private func binding(_ kind: LinkPanelModel.Kind) -> Binding<Bool> {
        Binding { model.kind(in: windowID) == kind } set: { shown in
            if shown { model.show(kind, in: windowID) } else { model.close() }
        }
    }
}

struct LinkPanelFrame<Trailing: View, Content: View, Footer: View>: View {
    let title: String
    /// A word of the moment about the panel, beside the title or under it.
    var note: String?
    let actions: [String]
    var width: CGFloat = 460
    /// The parts that ↑ and ↓ scroll to.
    var stops: [String] = []
    @Binding var cursor: String?
    let run: (String) -> Void
    @ViewBuilder let trailing: Trailing
    @ViewBuilder let content: Content
    /// It stays when the content scrolls.
    @ViewBuilder let footer: Footer

    @State private var height: CGFloat = 0
    @State private var stop: String?
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private static var tallest: CGFloat { 400 }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: theme.spacing.m) {
                let name = Text(title)
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .fixedSize()
                let word = note.map { note in
                    Text(note)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .testNode("connection.note", role: "text", label: note)
                }
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: theme.spacing.m) {
                        name
                        Spacer(minLength: theme.spacing.m)
                        word?.fixedSize()
                    }
                    VStack(alignment: .leading, spacing: theme.spacing.xs) {
                        name
                        word?.wholeText()
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                trailing
            }
            .padding(.horizontal, theme.gutter)
            .frame(minHeight: theme.header)
            theme.border.frame(height: 1)
            ScrollViewReader { scroll in
                ScrollView {
                    content
                        .padding(.horizontal, theme.gutter)
                        .padding(.vertical, theme.spacing.l)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
                }
                .scrollBounceBehavior(.basedOnSize)
                .frame(height: min(height, Self.tallest))
                .onChange(of: cursor) { _, id in
                    if let id { scroll.scrollTo(id) }
                }
                .onChange(of: stop) { _, id in
                    if let id { scroll.scrollTo(id, anchor: .top) }
                }
            }
            footer
        }
        .frame(width: width, alignment: .leading)
        .keyMonitor(active: true, handle: handle)
        .background(PopoverKeyWindow())
    }

    private func handle(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        guard flags.isEmpty || flags == .shift && event.keyCode == 48 else { return false }
        switch event.keyCode {
        case 53: app.linkPanel.close()
        case 48: step(flags == .shift ? -1 : 1)
        case 125, 126:
            guard !stops.isEmpty else { return false }
            let at = stop.flatMap(stops.firstIndex) ?? 0
            stop = stops[min(max(at + (event.keyCode == 125 ? 1 : -1), 0), stops.count - 1)]
        case 36, 76:
            if let cursor, actions.contains(cursor) { run(cursor) }
        default: return false
        }
        return true
    }

    private func step(_ by: Int) {
        guard !actions.isEmpty else { return }
        guard let at = cursor.flatMap(actions.firstIndex) else { return cursor = by > 0 ? actions.first : actions.last }
        cursor = actions[(at + by + actions.count) % actions.count]
    }
}

extension LinkPanelFrame where Footer == EmptyView {
    init(title: String, note: String? = nil, actions: [String], cursor: Binding<String?>, run: @escaping (String) -> Void, @ViewBuilder trailing: () -> Trailing, @ViewBuilder content: () -> Content) {
        self.init(title: title, note: note, actions: actions, cursor: cursor, run: run, trailing: trailing, content: content) { EmptyView() }
    }
}

extension View {
    func panelCursor(_ on: Bool, _ theme: Theme) -> some View {
        overlay {
            if on {
                RoundedRectangle(cornerRadius: theme.radius.m + ButtonNodeView.ringGap)
                    .stroke(theme.accent, lineWidth: theme.focusRing)
                    .padding(-ButtonNodeView.ringGap)
            }
        }
    }
}

private struct ConnectionPanel: View {
    let windowID: String

    @State private var check: ConnectionCheck?
    @State private var cursor: String? = Self.run
    @State private var note: String?
    @State private var anchor = RowMenuAnchor()
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private static let run = "connection.run"
    private static let more = "connection.more"

    /// The computer of the workspace that the window shows.
    private var connection: Connection { (app.windows.window(windowID)?.active.flatMap(app.hosts.host) ?? app.client).connection }

    var body: some View {
        LinkPanelFrame(title: "Connection", note: note, actions: [Self.run, Self.more], cursor: $cursor, run: { $0 == Self.run ? start() : openMenu() }) {
            more
        } content: {
            if let check { content(check) }
        }
        .testNode("connection", role: "list")
        .onAppear { if check == nil { check = connection.makeCheck() } }
        .task(id: note) {
            guard note != nil else { return }
            try? await Task.sleep(for: .seconds(3))
            if !Task.isCancelled { note = nil }
        }
    }

    private var more: some View {
        Button(action: openMenu) {
            Image(systemName: "ellipsis")
                .font(theme.ui)
                .foregroundStyle(theme.text2)
                .frame(width: theme.control, height: theme.control)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .background(RowMenuAnchorView(anchor: anchor))
        .panelCursor(cursor == Self.more, theme)
        .help("More actions")
        .accessibilityLabel("More actions")
        .testMenu(Self.more, menu.map(\.layout))
    }

    private var menu: [ActionMenuEntry] {
        [
            ActionMenuEntry("Copy as Text", icon: "doc.on.doc") {
                Clipboard.copy(report)
                note = "Copied"
            },
            ActionMenuEntry("Report a Problem", icon: "exclamationmark.circle") { note = app.reportProblem(report, in: windowID) },
        ]
    }

    private var report: String {
        check?.report(connection.status, path: connection.path, log: connection.log) ?? ""
    }

    private func openMenu() {
        let entries = menu
        DispatchQueue.main.async { ActionMenu.popUp(entries, at: anchor.view, dark: theme.isDark) }
    }

    private func start() {
        guard let check, !check.running else { return }
        Task { await check.run() }
    }

    private func content(_ check: ConnectionCheck) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                Text(connection.status.line)
                    .foregroundStyle(theme.foreground)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: theme.spacing.m)
                Text("Path  " + (connection.path?.label ?? NetworkPath.local.label))
                    .foregroundStyle(theme.muted)
                    .fixedSize()
            }
            .font(theme.ui)
            .testNode("connection.status", role: "text", label: connection.status.line)
            CardButton(label: check.running ? "Checking" : check.finishedAt == nil ? "Run check" : "Run again", icon: check.running ? nil : LinkPanelModel.icon, tone: check.running ? .plain : .primary, disabled: check.running, action: start)
                .panelCursor(cursor == Self.run, theme)
                .id(Self.run)
                .testNode(Self.run, role: "button", label: check.running ? "Checking" : "Run")
            ForEach(check.steps) { StepRow(step: $0) }
            Text(check.footer)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .fixedSize(horizontal: false, vertical: true)
                .testNode("connection.footer", role: "text", label: check.footer)
            theme.border.frame(height: 1)
            Text("Recent attempts")
                .font(theme.strong)
                .foregroundStyle(theme.foreground)
            if connection.log.attempts.isEmpty {
                Text("No attempts yet")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            ForEach(connection.log.attempts.reversed()) { attempt in
                PanelRow(icon: attempt.ok ? "checkmark.circle" : "xmark.circle", ink: attempt.ok ? theme.successInk : theme.dangerInk, title: attempt.title, trailing: attempt.when) {
                    Text(attempt.summary).foregroundStyle(theme.muted)
                }
                .testNode("connection.attempt", role: "text", label: [attempt.title, attempt.when, attempt.summary].joined(separator: " · "))
            }
        }
    }
}

private struct StepRow: View {
    let step: CheckStep

    @Environment(\.theme) private var theme

    var body: some View {
        PanelRow(icon: icon, ink: ink, title: step.title, faded: step.verdict == .skipped) {
            if let detail = step.detail {
                Text(detail).foregroundStyle(step.verdict == .fail ? theme.dangerInk : theme.muted)
            }
            if let hint = step.hint {
                Text(hint).foregroundStyle(theme.text2)
            }
        }
        .testNode("connection.step." + step.id, role: "text", label: [step.title, step.detail, step.hint].compactMap(\.self).joined(separator: " · "))
    }

    private var icon: String? {
        switch step.verdict {
        case .running: nil
        case .pass: "checkmark.circle"
        case .fail: "xmark.circle"
        case .skipped: "minus.circle"
        }
    }

    private var ink: Color {
        switch step.verdict {
        case .pass: theme.successInk
        case .fail: theme.dangerInk
        case .running, .skipped: theme.muted
        }
    }
}

struct PanelRow<Lines: View>: View {
    let icon: String?
    let ink: Color
    let title: String
    var faded = false
    var trailing: String?
    @ViewBuilder let lines: Lines

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            Group {
                if let icon {
                    Image(systemName: icon).foregroundStyle(ink)
                } else {
                    ProgressView().controlSize(.mini)
                }
            }
            .frame(width: 16)
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                    Text(title)
                        .foregroundStyle(faded ? theme.muted : theme.foreground)
                        .fixedSize(horizontal: false, vertical: true)
                    if let trailing {
                        Spacer(minLength: theme.spacing.m)
                        Text(trailing)
                            .font(theme.uiSmall.monospacedDigit())
                            .foregroundStyle(theme.muted)
                            .fixedSize()
                    }
                }
                .font(theme.ui)
                lines
                    .font(theme.uiSmall)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
