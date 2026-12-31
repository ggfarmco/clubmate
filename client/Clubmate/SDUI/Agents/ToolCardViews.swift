import SwiftUI

import ClubmateKit
import ClubmateClient

struct ToolCardNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    private var oneLine: Bool { node.toolKind == .read || node.toolKind == .search }

    @ViewBuilder private var head: some View {
        Image(systemName: node.toolKind.symbol)
            .foregroundStyle(theme.muted)
            .frame(width: theme.indent + theme.spacing.s)
        Text(node.string("title") ?? "")
            .foregroundStyle(node.toolStatus == .cancelled ? theme.muted : theme.foreground)
            .lineLimit(oneLine ? 1 : 3)
            .truncationMode(.label)
            .textSelection(.enabled)
        if oneLine { ToolCardButtons(node: node) }
    }

    private var status: some View {
        ToolStatusView(status: node.toolStatus, word: node.toolStatusWord, icon: node.toolStatusIcon)
    }

    var body: some View {
        let toolBody = oneLine ? nil : node.toolBody()
        VStack(alignment: .leading, spacing: 0) {
            Group {
                if node.toolStatusWord == nil {
                    HStack(spacing: theme.spacing.l) {
                        head
                        Spacer(minLength: theme.gutter)
                        status
                    }
                } else {
                    TrailingOrBelow(spacing: theme.spacing.l, indent: theme.indent + theme.spacing.s + theme.spacing.l, head: { head }, tail: { status })
                }
            }
            .padding(.horizontal, theme.gutter + theme.spacing.s)
            .padding(.vertical, theme.spacing.m)
            ToolSlotLines(node: node)
            if let toolBody {
                theme.border.frame(height: 1)
                if toolBody.format == .diff {
                    DiffCardBody(node: node, toolBody: toolBody)
                } else {
                    ToolBodyView(toolBody: toolBody).equatable()
                }
            }
            if node.bool("truncated") == true {
                TruncatedNote()
            }
            if !oneLine, !ToolCardButtons.below(node, body: toolBody).isEmpty {
                theme.border.frame(height: 1)
                HStack(spacing: theme.spacing.m) {
                    ToolCardButtons(node: node, actions: ToolCardButtons.below(node, body: toolBody))
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, theme.gutter + theme.spacing.s)
                .padding(.vertical, theme.spacing.m)
            }
        }
        .font(theme.ui)
        .frame(maxWidth: .infinity, alignment: .leading)
        .agentCard()
    }
}

struct ToolCardButtons: View {
    let node: SDUINode
    var actions: [SDUICardAction]?
    var shortcuts: [String: String] = [:]
    var icons = true

    @Environment(\.chatScreen) private var screen

    @Environment(\.sduiDispatch) private var dispatch

    var body: some View {
        ForEach(actions ?? node.cardActions()) { action in
            CardButton(label: action.label, icon: icons ? action.icon : nil, shortcut: shortcuts[action.action] ?? fileKey(action)) {
                if action.action == "showAll", let ref = action.value.stringValue, ref.hasPrefix("blob:"), let screen {
                    Task {
                        do {
                            let output = try await screen.client.blob(ref, of: screen.model.ref)
                            let file = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".txt")
                            try output.data.write(to: file, options: .atomic)
                            if !NSWorkspace.shared.open(file) { dispatch.banner?.show("Could not open the output.") }
                        } catch {
                            dispatch.banner?.show(error.localizedDescription)
                        }
                    }
                } else {
                    dispatch(node, .named(action.action, action.value))
                }
            }
        }
    }

    private func fileKey(_ action: SDUICardAction) -> String? {
        action.action == TranscriptBlocks.openFile && node.id != nil && TranscriptBar.shared.block == node.id ? TranscriptChord.fileLabel : nil
    }

    static func below(_ node: SDUINode, body: SDUIToolBody?) -> [SDUICardAction] {
        let actions = node.cardActions()
        guard body?.format == .diff else { return actions }
        return actions.filter { !SDUINode.fileBarActions.contains($0.action) }
    }
}

struct DiffCardBody: View {
    let node: SDUINode
    let toolBody: SDUIToolBody

    @Environment(\.theme) private var theme

    var body: some View {
        let files = toolBody.files
        let actions = node.cardActions().filter { SDUINode.fileBarActions.contains($0.action) }
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: theme.spacing.m) {
                if let first = files.first {
                    DiffFileHeading(file: first)
                }
                Spacer(minLength: theme.gutter)
                ToolCardButtons(node: node, actions: actions, shortcuts: [:], icons: false)
            }
            .padding(.horizontal, theme.gutter + theme.spacing.s)
            .padding(.vertical, theme.spacing.s)
            .frame(minHeight: theme.rowHeight)
            theme.border.frame(height: 1)
            CappedScroll {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(files.enumerated()), id: \.offset) { index, file in
                        if index > 0 {
                            DiffFileHeading(file: file)
                                .padding(.horizontal, theme.gutter + theme.spacing.s)
                                .padding(.vertical, theme.spacing.s)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(theme.surface1, ignoresSafeAreaEdges: [])
                        }
                        DiffLines(file: file)
                    }
                }
                .font(theme.mono)
                .textSelection(.enabled)
                .padding(.vertical, theme.spacing.m)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(theme.surface2, ignoresSafeAreaEdges: [])
        }
    }
}

private struct DiffFileHeading: View {
    let file: DiffFile

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            if let path = file.path {
                Text(path)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                    .truncationMode(.path)
                    .help(path)
                    .layoutPriority(1)
            }
            Text("+\(file.added)").foregroundStyle(theme.successInk).fixedSize()
            Text("−\(file.removed)").foregroundStyle(theme.dangerInk).fixedSize()
        }
        .font(theme.monoSmall)
    }
}

private struct DiffLines: View {
    let file: DiffFile

    @Environment(\.theme) private var theme

    var body: some View {
        let width = file.numberWidth
        ForEach(Array(file.lines.enumerated()), id: \.offset) { _, line in
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                if width > 0 {
                    Text(number(line.number, width: width))
                        .foregroundStyle(theme.faint)
                        .textSelection(.disabled)
                }
                Text(theme.diffSign(line.kind))
                    .foregroundStyle(theme.diffInk(line.kind))
                    .textSelection(.disabled)
                Text(line.text.isEmpty ? " " : line.text)
                    .foregroundStyle(line.kind == .hunk ? theme.accentInk : theme.foreground)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, theme.gutter + theme.spacing.s)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(theme.diffTint(line.kind), ignoresSafeAreaEdges: [])
        }
    }

    private func number(_ value: Int?, width: Int) -> String {
        let text = value.map(String.init) ?? ""
        return String(repeating: " ", count: max(0, width - text.count)) + text
    }
}

struct TruncatedNote: View {
    @Environment(\.theme) private var theme

    var body: some View {
        Text("Output truncated")
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.horizontal, theme.gutter + theme.spacing.s)
            .padding(.vertical, theme.spacing.s)
    }
}

struct ToolSlotLines: View {
    let node: SDUINode

    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    var body: some View {
        if node.toolSlotHeld != nil || node.toolSlotWait != nil {
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                if let held = node.toolSlotHeld {
                    HStack(spacing: 0) {
                        Text("Held by ")
                        if let session = held.session {
                            Button(held.title) { dispatch(node, .named("openSlotHolder", .string(session))) }
                                .buttonStyle(.plain)
                                .foregroundStyle(theme.accentInk)
                                .lineLimit(1)
                        } else {
                            Text(held.title).lineLimit(1)
                        }
                        if !held.rest.isEmpty {
                            Text(" · " + held.rest).lineLimit(1).truncationMode(.middle)
                        }
                    }
                }
                if let wait = node.toolSlotWait {
                    Text(wait).wholeText()
                }
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.horizontal, theme.gutter + theme.spacing.s)
            .padding(.vertical, theme.spacing.m)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct ToolStatusView: View {
    let status: ToolStatus
    var word: String?
    var icon: String?

    @Environment(\.theme) private var theme

    var body: some View {
        if let word {
            HStack(spacing: theme.spacing.xs) {
                if let icon {
                    Image(systemName: SymbolName.resolve(icon))
                }
                Text(word)
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
        } else {
            mark
        }
    }

    @ViewBuilder private var mark: some View {
        switch status {
        case .pending, .inProgress:
            ProgressView().controlSize(.mini)
        case .failed:
            Label("Failed", systemImage: "xmark.circle.fill")
                .font(theme.uiSmall)
                .foregroundStyle(theme.dangerInk)
        case .cancelled:
            Text("Cancelled")
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
        case .completed:
            Image(systemName: "checkmark")
                .font(theme.uiSmall)
                .foregroundStyle(theme.successInk)
        case .other:
            EmptyView()
        }
    }
}

struct ToolStatusSlot: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    static func words(_ node: SDUINode) -> Bool {
        node.toolStatusWord != nil || node.toolStatus == .cancelled
    }

    var body: some View {
        Color.clear
            .frame(width: theme.indent * theme.uiSize / Theme.baseSize, height: 1)
            .overlay {
                if !Self.words(node) {
                    ToolStatusView(status: node.toolStatus)
                        .labelStyle(.iconOnly)
                        .fixedSize()
                }
            }
    }
}

struct ToolBodyView: View, Equatable {
    let toolBody: SDUIToolBody

    @Environment(\.theme) private var theme

    nonisolated static func == (lhs: ToolBodyView, rhs: ToolBodyView) -> Bool {
        lhs.toolBody == rhs.toolBody
    }

    var body: some View {
        CappedScroll {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(Array(toolBody.lines.enumerated()), id: \.offset) { _, line in
                    Text(line.text.isEmpty ? " " : line.text)
                        .foregroundStyle(color(line.kind))
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.horizontal, theme.gutter + theme.spacing.s)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(theme.diffTint(line.kind), ignoresSafeAreaEdges: [])
                }
            }
            .font(theme.mono)
            .textSelection(.enabled)
            .padding(.vertical, theme.spacing.m)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(theme.surface2, ignoresSafeAreaEdges: [])
    }

    private func color(_ kind: DiffLine.Kind) -> Color {
        switch kind {
        case .added: theme.successInk
        case .removed: theme.dangerInk
        case .hunk: theme.accentInk
        case .context: theme.foreground
        }
    }
}
