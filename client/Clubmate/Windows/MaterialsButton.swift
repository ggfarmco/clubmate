import SwiftUI

import ClubmateProtocol
import ClubmateClient
import ClubmateKit

@MainActor @Observable
final class MaterialsShown {
    static let shared = MaterialsShown()

    var session: String?
}

struct MaterialsButton: View {
    let materials: SDUIHeaderMaterials
    var compact = false

    @State private var hovering = false
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch

    private var shown: Bool {
        MaterialsShown.shared.session == materials.session
    }

    private func show(_ on: Bool) {
        MaterialsShown.shared.session = on ? materials.session : nil
    }

    var body: some View {
        Button { show(!shown) } label: {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "doc.text")
                if !compact { Text("Materials") }
                if materials.waiting > 0 {
                    Text("\(materials.waiting)")
                        .font(theme.count.monospacedDigit())
                        .foregroundStyle(theme.warningInk)
                }
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.text2)
            .padding(.horizontal, theme.spacing.s)
            .frame(height: theme.rowHeight)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering || shown ? theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .fixedSize()
        .help("Your answers and the documents of this session")
        .accessibilityLabel(materials.waiting > 0 ? "Materials, \(materials.waiting) need you" : "Materials")
        .testNode("header.materials", role: "button", label: "Materials \(materials.waiting)")
        .popover(isPresented: Binding { shown } set: { if !$0 { show(false) } }, arrowEdge: .bottom) {
            MaterialsList(materials: materials, session: app.sessions.existing(dispatch.workspaceID)) { show(false) }
                .environment(\.theme, theme)
                .glassPopover(theme.surface3)
                .onDisappear { if shown { show(false) } }
        }
    }
}

private struct Material: Identifiable, Equatable {
    let id: String
    let section: MaterialSection
    let title: String
    let detail: String
    let path: String?
    let at: Date?
    let waits: Bool
    let gone: String?
    let message: Bool

    init?(_ json: JSONValue) {
        guard let id = json["id"]?.stringValue, let title = json["title"]?.stringValue else { return nil }
        self.id = id
        self.title = title
        detail = json["detail"]?.stringValue ?? ""
        path = json["path"]?.stringValue
        at = json["at"]?.stringValue.flatMap { try? Date($0, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: $0.contains("."))) }
        waits = json["waits"]?.boolValue == true
        section = MaterialSection(waiting: waits, decision: json["kind"]?.stringValue == "decision")
        gone = json["gone"]?.stringValue
        message = json["message"]?.boolValue == true
    }
}

private struct MaterialsList: View {
    let materials: SDUIHeaderMaterials
    let session: WorkspaceSession?
    @State private var model: ScreenModel?
    let close: () -> Void

    @State private var items: [Material]?
    @State private var failed = false
    @State private var slow = false
    @State private var asked = 0
    @State private var opened: Set<Section> = []
    @State private var cursor: String?
    @State private var height: CGFloat = 0
    @Environment(\.theme) private var theme

    private static let width: CGFloat = 420
    private static let tallest: CGFloat = 480

    private typealias Section = MaterialSection

    private enum Row: Identifiable {
        case item(Material)
        case more(Section, Int)

        var id: String {
            switch self {
            case .item(let item): item.id
            case .more(let section, _): "more/" + section.rawValue
            }
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("Materials")
                .font(theme.strong)
                .foregroundStyle(theme.foreground)
                .padding(.horizontal, theme.gutter)
                .frame(height: theme.header)
            content
        }
        .padding(.bottom, theme.spacing.m)
        .frame(width: Self.width, alignment: .leading)
        .testNode("materials.list", role: "list")
        .keyMonitor(active: true, handle: handle)
        .background(PopoverKeyWindow())
        .task(id: asked) { await load() }

    }

    @ViewBuilder
    private var content: some View {
        if let items, !items.isEmpty {
            list(items)
        } else if items != nil {
            note(Text("Nothing here yet. Your answers and the documents that the agent shows appear here.").foregroundStyle(theme.muted))
        } else if failed {
            HStack(spacing: theme.spacing.s) {
                Text("Agents did not answer.").foregroundStyle(theme.dangerInk)
                Button("Try again") { asked += 1 }
                    .buttonStyle(.plain)
                    .foregroundStyle(theme.accentInk)
                    .testNode("materials.retry", role: "button", label: "Try again")
            }
            .font(theme.ui)
            .padding(.horizontal, theme.gutter)
        } else {
            note(Text(slow ? "Loading…" : " ").foregroundStyle(theme.muted))
        }
    }

    private func note(_ text: Text) -> some View {
        text
            .font(theme.ui)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, theme.gutter)
    }

    private func list(_ items: [Material]) -> some View {
        let at = current?.id
        return ScrollViewReader { scroll in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Section.allCases, id: \.self) { section in
                        let rows = rows(section, items)
                        if !rows.isEmpty {
                            head(section, items.count(where: { $0.section == section }))
                            ForEach(rows) { row in
                                view(row, selected: row.id == at)
                                    .id(row.id)
                            }
                        }
                    }
                }
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .frame(height: min(height, Self.tallest - theme.header - theme.spacing.m))
            .onChange(of: cursor) { _, id in
                if let id { scroll.scrollTo(id) }
            }
        }
    }

    private func head(_ section: Section, _ count: Int) -> some View {
        HStack {
            Text(section.rawValue)
            Spacer()
            Text("\(count)").monospacedDigit()
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .padding(.horizontal, theme.gutter)
        .frame(height: theme.control)
    }

    @ViewBuilder
    private func view(_ row: Row, selected: Bool) -> some View {
        switch row {
        case .item(let item):
            MaterialRow(item: item, selected: selected, open: { open(item) }, jump: { jump(item) })
        case .more(let section, let left):
            MoreRow(text: "Show \(left) more", selected: selected) { expand(section) }
                .testRow(row.id, label: "Show \(left) more", selected: false, focused: selected)
        }
    }

    private func rows(_ section: Section, _ items: [Material]) -> [Row] {
        let all = items.filter { $0.section == section }
        guard !opened.contains(section), all.count > section.previewCount else { return all.map(Row.item) }
        return all.prefix(section.previewCount).map(Row.item) + [.more(section, all.count - section.previewCount)]
    }

    private var rows: [Row] {
        Section.allCases.flatMap { rows($0, items ?? []) }
    }

    private var current: Row? {
        rows.first { $0.id == cursor } ?? rows.first
    }

    private func expand(_ section: Section) {
        let next = (items ?? []).filter { $0.section == section }.dropFirst(section.previewCount).first
        opened.insert(section)
        cursor = next?.id
    }

    private func load() async {
        failed = false
        slow = false
        let late = Task {
            try await Task.sleep(for: .milliseconds(300))
            slow = true
        }
        defer { late.cancel() }
        guard let screens = session?.screens else { failed = true; return }
        let ref = screens.screen("agents.materials", ["session": materials.session])
        let page = screens.client.open(ref)
        model = page
        defer { screens.client.close(ref) }
        if asked > 0 { screens.client.retry(ref) }
        for await (tree, status, refusal) in Observations({ (page.tree, page.status, page.refusal) }) {
            guard !Task.isCancelled else { return }
            if let values = tree?.props["materials"]?.arrayValue {
                items = values.compactMap(Material.init)
                failed = false
            } else if status != .loading || refusal != nil {
                failed = true
            }
        }
    }

    private func open(_ item: Material) {
        if item.section == .decisions { return jump(item) }
        guard item.gone == nil, let model else { return }
        session?.store?.markUser()
        model.send(node: "materials", action: "select", value: .string(item.id))
        if model.acting != nil { close() }
    }

    private func jump(_ item: Material) {
        guard let row = model?.tree?.props["anchors"]?[item.id]?.stringValue else { return }
        TranscriptJump.shared.expect(materials.session, row: row)
        close()
    }

    private func move(_ by: Int) {
        let rows = rows
        guard !rows.isEmpty else { return }
        let index = rows.firstIndex { $0.id == current?.id } ?? 0
        cursor = rows[min(max(index + by, 0), rows.count - 1)].id
    }

    private func handle(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        guard flags.isEmpty || flags == .option && [36, 76].contains(event.keyCode) else { return false }
        switch event.keyCode {
        case 53: close()
        case 125: move(1)
        case 126: move(-1)
        case 36, 76:
            switch current {
            case .item(let item): flags == .option ? jump(item) : open(item)
            case .more(let section, _): expand(section)
            case nil: if failed { asked += 1 }
            }
        default: return false
        }
        return true
    }
}

private struct MaterialRow: View {
    let item: Material
    let selected: Bool
    let open: () -> Void
    let jump: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            Image(systemName: (item.section == .decisions) ? "checkmark" : "doc.text")
                .foregroundStyle(item.waits ? theme.warningInk : theme.muted)
                .frame(width: 16)
            VStack(alignment: .leading, spacing: 0) {
                Text(item.title)
                    .font(theme.ui)
                    .foregroundStyle(item.gone == nil ? theme.foreground : theme.muted)
                    .lineLimit(2)
                Text(item.gone ?? item.detail)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let at = item.at {
                Text(Self.time(at, now: Date()))
                    .font(theme.uiSmall.monospacedDigit())
                    .foregroundStyle(theme.muted)
                    .fixedSize()
            }
            if item.section != .decisions, item.message {
                Button(action: jump) {
                    Image(systemName: "bubble.left")
                        .foregroundStyle(theme.muted)
                        .frame(width: theme.rowHeight, height: theme.rowHeight)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .focusable(false)
                .help("Show in chat ⌥↩")
                .accessibilityLabel("Show in chat")
                .testNode(item.id + "/chat", role: "button", label: "Show in chat")
            }
        }
        .padding(.horizontal, theme.gutter)
        .padding(.vertical, theme.spacing.s)
        .rowHighlight(selected ? theme.selected : hovering ? theme.hover : .clear, bar: selected ? theme.accent : nil, text: theme.gutter)
        .contentShape(Rectangle())
        .onHover { hovering = $0 }
        .onTapGesture(perform: open)
        .help([item.title, item.path ?? item.detail].joined(separator: "\n"))
        .accessibilityAddTraits(.isButton)
        .testRow(item.id, label: [item.title, item.gone ?? item.detail].joined(separator: " · "), selected: false, focused: selected)
    }

    static func time(_ at: Date, now: Date) -> String {
        if now.timeIntervalSince(at) < 60 { return "now" }
        let posix = Locale(identifier: "en_US_POSIX")
        if Calendar.current.isDate(at, inSameDayAs: now) { return at.formatted(.verbatim("\(hour: .twoDigits(clock: .twentyFourHour, hourCycle: .zeroBased)):\(minute: .twoDigits)", locale: posix, timeZone: .current, calendar: .current)) }
        return at.formatted(.dateTime.month(.abbreviated).day().locale(Locale(identifier: "en_US")))
    }
}

private struct MoreRow: View {
    let text: String
    let selected: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Text(text)
                .font(theme.ui)
                .foregroundStyle(theme.text2)
                .padding(.leading, theme.gutter + 16 + theme.spacing.m)
                .frame(maxWidth: .infinity, minHeight: theme.control, alignment: .leading)
                .rowHighlight(selected ? theme.selected : hovering ? theme.hover : .clear, bar: selected ? theme.accent : nil, text: theme.gutter)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
    }
}
