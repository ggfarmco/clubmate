import SwiftUI

import CompanionKit

struct ToolRow: View {
    let tool: ToolCall
    @Fold private var expanded: Bool

    init(tool: ToolCall, key: String? = nil) {
        self.tool = tool
        _expanded = Fold(key)
    }

    var body: some View {
        ToolLine(tool: tool, expanded: $expanded)
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .background(Color.surface1, in: .rect(cornerRadius: 20))
            .overlay {
                if tool.countsFailed {
                    RoundedRectangle(cornerRadius: 20).strokeBorder(Color.danger.opacity(0.5), lineWidth: 1)
                }
            }
    }
}

struct SubagentStop: Equatable {
    let session: String
    let enabled: Bool
    let run: @MainActor (String) async -> Bool

    static func == (a: Self, b: Self) -> Bool {
        a.session == b.session && a.enabled == b.enabled
    }
}

struct ToolCallLoader: Equatable {
    let session: String
    let load: @MainActor (String) async -> ToolCall?

    static func == (a: Self, b: Self) -> Bool {
        a.session == b.session
    }
}

struct Opener: Equatable {
    let key: String
    let run: @MainActor (String) -> Void

    @MainActor func callAsFunction(_ target: String) {
        run(target)
    }

    static func == (a: Self, b: Self) -> Bool {
        a.key == b.key
    }
}

extension EnvironmentValues {
    @Entry var subagentStop: SubagentStop?
    @Entry var toolCallLoader: ToolCallLoader?
    @Entry var openDoc: Opener?
    @Entry var openTask: Opener?
    @Entry var openCard: Opener?
    @Entry var openSession: Opener?
}

struct ToolLine: View {
    let tool: ToolCall
    @Binding var expanded: Bool
    var link = false
    @Environment(\.subagentStop) private var stop
    @Environment(\.openDoc) private var openDoc
    @Environment(\.toolCallLoader) private var loader
    @Environment(\.openSession) private var openSession
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var stopping = false
    @State private var confirmingStop = false
    @State private var full: ToolCall?
    @State private var loadFailed = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                guard hasDetails else { return }
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: tool.kind.symbol)
                        .foregroundStyle(Color.captionInk)
                        .frame(width: 20)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(tool.displayTitle)
                            .font(tool.kind == .execute ? .mono(.callout) : .callout)
                            .lineLimit(1)
                            .foregroundStyle(tool.countsFailed ? Color.danger : .primary)
                        if tool.stoppable {
                            TimelineView(.periodic(from: .now, by: 30)) { timeline in
                                Text(stopping ? "Stopping…" : tool.runningLine(now: timeline.date))
                                    .font(.footnote)
                                    .foregroundStyle(Color.captionInk)
                                    .lineLimit(1)
                            }
                        }
                        if sizeClass != .regular, let line = statusLine {
                            HStack(spacing: 4) {
                                if let icon = tool.gate?.icon?.nilIfEmpty {
                                    Image(systemName: icon).font(.caption)
                                }
                                Text(line).lineLimit(1)
                            }
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                        }
                    }
                    Spacer(minLength: 6)
                    if tool.hasDiffs {
                        ChangeCounts(changes: tool.changes)
                    }
                    if statusLine != nil {
                        if sizeClass == .regular, let word = tool.gate?.word?.nilIfEmpty {
                            HStack(spacing: 4) {
                                if let icon = tool.gate?.icon?.nilIfEmpty {
                                    Image(systemName: icon)
                                }
                                Text(word).lineLimit(1)
                            }
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                            .fixedSize()
                        }
                    } else if let word = tool.gate?.word?.nilIfEmpty {
                        Text(word)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    } else {
                        ToolStatusIcon(status: tool.status)
                    }
                    if hasDetails {
                        Image(systemName: "chevron.right")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(Color.faint)
                            .rotationEffect(.degrees(expanded ? 90 : 0))
                    }
                }
                .frame(minHeight: 28)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .allowsHitTesting(hasDetails || tool.stoppable)
            .contextMenu {
                if tool.stoppable, let stop {
                    Button("Stop Subagent…", systemImage: "stop.circle", role: .destructive) { confirmingStop = true }
                        .disabled(!stop.enabled || stopping)
                }
            }
            .confirmationDialog("Stop this subagent?", isPresented: $confirmingStop, titleVisibility: .visible) {
                Button("Stop Subagent", role: .destructive) {
                    guard let stop else { return }
                    stopping = true
                    Task { stopping = await stop.run(tool.id) }
                }
            } message: {
                Text("Only this subagent stops. The session keeps running.")
            }
            if let doc = tool.doc, let openDoc {
                if link {
                    Button("Open \(URL(filePath: doc).lastPathComponent)") { openDoc(doc) }
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(.tint)
                        .lineLimit(1)
                        .buttonStyle(.plain)
                        .padding(.leading, 30)
                } else {
                    PlainCapsule(title: "Open", tint: .primary) { openDoc(doc) }
                        .accessibilityLabel("Open \(URL(filePath: doc).lastPathComponent)")
                }
            }
            if expanded {
                let shown = full ?? tool
                if let held = tool.gate?.held {
                    heldBy(held)
                }
                if let wait = tool.gate?.wait?.nilIfEmpty {
                    Text(wait)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .accessibilityIdentifier("tool.slotWait")
                }
                ForEach(Array(shown.diffs.enumerated()), id: \.offset) { _, diff in
                    DiffView(diff: diff)
                }
                if let command = shown.command, !shown.hasDiffs {
                    CodeBlock(text: command)
                }
                if !shown.output.isEmpty {
                    CodeBlock(text: shown.output)
                }
                if tool.isSlim, full == nil {
                    fetching
                }
            }
        }
        .onChange(of: tool.stoppable) { _, _ in stopping = false }
        .task(id: FetchKey(expanded: expanded, tool: tool, failed: loadFailed)) {
            guard expanded, tool.isSlim, !loadFailed else { return }
            guard let call = await loader?.load(tool.id) else {
                if !Task.isCancelled, full == nil { loadFailed = true }
                return
            }
            full = call
        }
    }

    private struct FetchKey: Equatable {
        let expanded: Bool
        let tool: ToolCall
        let failed: Bool
    }

    @ViewBuilder
    private var fetching: some View {
        if loadFailed {
            HStack(spacing: 8) {
                Text("Couldn't load the output")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                Button("Try Again") { loadFailed = false }
                    .font(.footnote.weight(.semibold))
                    .buttonStyle(.plain)
                    .foregroundStyle(.tint)
                    .frame(minHeight: 44)
            }
            .padding(.leading, 30)
        } else {
            HStack(spacing: 8) {
                ProgressView()
                    .controlSize(.small)
                Text("Loading…")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            .padding(.leading, 30)
            .frame(minHeight: 28)
            .accessibilityIdentifier("tool.loading")
        }
    }

    private var hasDetails: Bool {
        tool.hasDetails || tool.gate?.held != nil || tool.gate?.wait?.isEmpty == false
    }

    private var statusLine: String? {
        tool.gate?.line?.nilIfEmpty
    }

    @ViewBuilder
    private func heldBy(_ held: CallBlock.Held) -> some View {
        if let session = held.session?.nilIfEmpty, let openSession {
            Button { openSession(session) } label: {
                Text("Held by \(Text(held.title).foregroundStyle(.tint))\(held.rest?.nilIfEmpty.map { " · " + $0 } ?? "")")
            }
            .buttonStyle(.plain)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .frame(minHeight: 32, alignment: .leading)
            .accessibilityIdentifier("tool.slotHeld")
            .accessibilityHint("Opens \(held.title)")
        } else {
            Text(held.text)
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .accessibilityIdentifier("tool.slotHeld")
        }
    }
}

struct ToolGroupRow: View {
    let group: ToolGroup
    @Fold private var expanded: Bool
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.foldScope) private var scope

    init(id: String, group: ToolGroup) {
        self.group = group
        _expanded = Fold(id)
    }

    static let listed = 3

    var body: some View {
        if navigation.layout == .compact {
            folded
        } else {
            list
        }
    }

    private var list: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(group.title)
                .font(.footnote)
                .foregroundStyle(group.failed ? Color.danger : Color.captionInk)
            ForEach(expanded ? group.calls : Array(group.calls.prefix(Self.listed)), id: \.id) { call in
                line(call, link: true)
            }
            if group.calls.count > Self.listed {
                Button(expanded ? "Show fewer" : "Show all \(group.calls.count)") {
                    Motion.disclose { expanded.toggle() }
                }
                .font(.footnote.weight(.semibold))
                .foregroundStyle(.tint)
                .buttonStyle(.plain)
                .frame(minHeight: 32)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.surface1, in: .rect(cornerRadius: 20))
        .overlay {
            if group.failed {
                RoundedRectangle(cornerRadius: 20).strokeBorder(Color.danger.opacity(0.5), lineWidth: 1)
            }
        }
    }

    private func line(_ call: ToolCall, link: Bool = false) -> some View {
        ToolLine(tool: call, expanded: Binding(
            get: { FoldStore.shared.isOpen(call.id, false, scope: scope) },
            set: { FoldStore.shared.set(call.id, $0, scope: scope) }
        ), link: link)
        .cursorBar(call.id)
    }

    private var folded: some View {
        VStack(alignment: .leading, spacing: 10) {
            Button {
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: 12) {
                    Image(systemName: group.symbol)
                        .foregroundStyle(Color.captionInk)
                        .frame(width: 22)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(group.title)
                            .font(.callout)
                            .foregroundStyle(group.failed ? Color.danger : .primary)
                        if !expanded {
                            HStack(spacing: 4) {
                                Text(group.detail)
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                                    .layoutPriority(-1)
                                if group.changes.added + group.changes.removed > 0 {
                                    ChangeCounts(changes: group.changes)
                                }
                            }
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                        }
                    }
                    Spacer(minLength: 6)
                    if let icon = group.runningIcon {
                        Image(systemName: icon).font(.footnote).foregroundStyle(Color.captionInk)
                    } else if group.running {
                        ProgressView().controlSize(.small)
                    }
                    Image(systemName: "chevron.right")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(Color.faint)
                        .rotationEffect(.degrees(expanded ? 90 : 0))
                }
                .frame(minHeight: 36)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("\(group.title): \(group.detail)")
            if expanded {
                ForEach(group.calls, id: \.id) { call in
                    line(call)
                }
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(Color.surface1, in: .rect(cornerRadius: 20))
        .overlay {
            if group.failed {
                RoundedRectangle(cornerRadius: 20).strokeBorder(Color.danger.opacity(0.5), lineWidth: 1)
            }
        }
    }
}

struct ChangeCounts: View {
    let changes: (added: Int, removed: Int)

    var body: some View {
        HStack(spacing: 4) {
            Text("+\(changes.added)").foregroundStyle(Color.success)
            Text("−\(changes.removed)").foregroundStyle(Color.danger)
        }
        .font(.footnote.monospacedDigit().weight(.medium))
        .fixedSize()
    }
}

struct ToolStatusIcon: View {
    let status: ToolStatus

    var body: some View {
        switch status {
        case .pending, .inProgress:
            ProgressView().controlSize(.small)
        case .completed:
            Image(systemName: "checkmark").foregroundStyle(Color.captionInk).font(.caption.weight(.bold))
        case .failed:
            Image(systemName: "xmark").foregroundStyle(Color.danger).font(.caption.weight(.bold))
        case .cancelled:
            Image(systemName: "slash.circle").foregroundStyle(Color.captionInk).font(.caption)
        case .other:
            EmptyView()
        }
    }
}

struct DiffView: View {
    let fileName: String
    let lines: [DiffLine]
    var limit = 400

    init(diff: ToolCall.FileDiff, limit: Int = 400) {
        self.init(fileName: diff.fileName, lines: diff.lines, limit: limit)
    }

    init(fileName: String, lines: [DiffLine], limit: Int = 400) {
        self.fileName = fileName
        self.lines = lines
        self.limit = limit
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Label(fileName, systemImage: "doc")
                .font(.caption.weight(.semibold))
                .foregroundStyle(Color.captionInk)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
            ScrollView(.horizontal, showsIndicators: false) {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(lines.prefix(limit).enumerated()), id: \.offset) { _, line in
                        HStack(spacing: 6) {
                            Text(sign(line.kind))
                                .foregroundStyle(color(line.kind))
                                .frame(width: 10)
                            Text(line.text.isEmpty ? " " : line.text)
                        }
                        .font(.mono(.caption))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(color(line.kind).opacity(line.kind == .context ? 0 : 0.12))
                    }
                }
            }
            .padding(.bottom, 6)
        }
        .background(Color.ground, in: .rect(cornerRadius: 16))
    }

    private func sign(_ kind: DiffLine.Kind) -> String {
        switch kind {
        case .added: "+"
        case .removed: "−"
        case .hunk, .context: " "
        }
    }

    private func color(_ kind: DiffLine.Kind) -> Color {
        switch kind {
        case .added: Color.success
        case .removed: Color.danger
        case .hunk: .accentColor
        case .context: Color.captionInk
        }
    }
}

struct PlanCard: View {
    let items: [PlanItem]
    @Fold private var showingDone: Bool

    init(items: [PlanItem], key: String? = nil) {
        self.items = items
        _showingDone = Fold(key)
    }

    var body: some View {
        let fold = PlanFold(items.map(\.status))
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Plan · \(fold.done) of \(fold.total)")
                    .monospacedDigit()
                    .foregroundStyle(Color.captionInk)
                Spacer()
                if fold.folds {
                    Button(showingDone ? "Hide done" : "Show done") {
                        Motion.disclose { showingDone.toggle() }
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(.tint)
                    .frame(minHeight: 44)
                    .padding(.vertical, -12)
                    .contentShape(.rect)
                }
            }
            .font(.subheadline)
            ForEach(Array(items.enumerated()).filter { fold.shows($0.element.status, showingDone: showingDone) }, id: \.offset) { _, item in
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    Image(systemName: symbol(item.status))
                        .foregroundStyle(color(item.status))
                        .frame(width: 20)
                    Text(item.content)
                        .fontWeight(item.status == .inProgress ? .semibold : .regular)
                        .foregroundStyle(item.status == .inProgress ? .primary : Color.captionInk)
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.surface1, in: .rect(cornerRadius: 20))
    }

    private func symbol(_ status: PlanStatus) -> String {
        switch status {
        case .completed: "checkmark"
        case .inProgress: "play.circle"
        case .pending: "circle"
        }
    }

    private func color(_ status: PlanStatus) -> Color {
        switch status {
        case .completed: Color.captionInk
        case .inProgress: .accentColor
        case .pending: Color.faint
        }
    }
}

struct HeldCallBlock: View {
    let call: ToolCall
    @Environment(\.openSession) private var openSession

    var body: some View {
        if let block = call.gate {
            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    Image(systemName: "checkmark.shield")
                        .foregroundStyle(block.neutral ? AnyShapeStyle(Color.captionInk) : AnyShapeStyle(.tint))
                        .frame(width: 20)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(block.title ?? "")
                            .font(.callout.weight(.semibold))
                        if let caption = block.caption?.nilIfEmpty {
                            Text(caption)
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                if block.input?.isEmpty == false || block.tool?.isEmpty == false {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        if let tool = block.tool?.nilIfEmpty {
                            Text(tool)
                                .font(.caption)
                                .foregroundStyle(Color.captionInk)
                        }
                        Text(block.input ?? "")
                            .font(.mono(.footnote))
                            .lineLimit(3)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(Color.surface2, in: .rect(cornerRadius: 8))
                }
                ForEach(Array(block.lines.enumerated()), id: \.offset) { index, line in
                    lineRow(line, index: index, neutral: block.neutral)
                }
                if let note = block.note?.nilIfEmpty {
                    Text(note)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.surface1, in: .rect(cornerRadius: 16))
            .overlay {
                if block.neutral {
                    RoundedRectangle(cornerRadius: 16).strokeBorder(Color.border, lineWidth: 1)
                } else {
                    RoundedRectangle(cornerRadius: 16).strokeBorder(Color.accentLineSoft, lineWidth: 1.5)
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("held." + call.id)
        }
    }

    @ViewBuilder
    private func lineRow(_ line: CallBlock.Line, index: Int, neutral: Bool) -> some View {
        if let review = line.review?.nilIfEmpty, let openSession {
            Button { openSession(review) } label: {
                lineLabel(line, neutral: neutral, opens: true)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("held.line.\(index)")
            .accessibilityHint("Opens the review")
        } else {
            lineLabel(line, neutral: neutral, opens: false)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("held.line.\(index)")
        }
    }

    private func lineLabel(_ line: CallBlock.Line, neutral: Bool, opens: Bool) -> some View {
        HStack(spacing: 8) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) {
                    lineText(line, lineLimit: 1)
                    state(line, neutral: neutral)
                    Spacer(minLength: 0)
                }
                VStack(alignment: .leading, spacing: 2) {
                    lineText(line, lineLimit: 2)
                    state(line, neutral: neutral)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            if opens {
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .background(Color.surface2, in: .rect(cornerRadius: 10))
        .contentShape(.rect(cornerRadius: 10))
    }

    private func lineText(_ line: CallBlock.Line, lineLimit: Int) -> some View {
        Text(line.text)
            .font(.footnote)
            .foregroundStyle(Color.primary)
            .lineLimit(lineLimit)
    }

    @ViewBuilder
    private func state(_ line: CallBlock.Line, neutral: Bool) -> some View {
        if let state = line.state?.nilIfEmpty {
            Text(state)
                .font(.footnote)
                .foregroundStyle(neutral ? AnyShapeStyle(Color.captionInk) : AnyShapeStyle(.tint))
                .lineLimit(1)
        }
    }
}
