import SwiftUI

import CompanionKit

/// The stages a card goes through. They take as many rows as the width needs.
struct StagesNode: View {
    let node: SDUINode

    @State private var width = 0.0
    @ScaledMetric(relativeTo: .caption) private var cell = 54.0
    @Environment(\.sduiInset) private var inset

    var body: some View {
        let stages = node.stages()
        let rows = SDUIStage.rows(stages, fit: width > 0 ? max(1, Int(width / cell)) : stages.count)
        VStack(spacing: 14) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                HStack(alignment: .top, spacing: 0) {
                    ForEach(Array(row.enumerated()), id: \.element.id) { index, stage in
                        StageMark(stage: stage, before: index == 0 ? nil : row[index - 1], last: index == row.count - 1)
                    }
                    ForEach(row.count ..< max(row.count, rows[0].count), id: \.self) { _ in
                        Color.clear.frame(maxWidth: .infinity, maxHeight: 1)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity)
        .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
        .padding(.vertical, 6)
        .padding(.horizontal, inset)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Stages")
        .accessibilityIdentifier("sdui.stages")
    }
}

private struct StageMark: View {
    let stage: SDUIStage
    let before: SDUIStage?
    let last: Bool

    @ScaledMetric(relativeTo: .caption) private var size = 19.0

    private var now: Bool { stage.state == .now }

    var body: some View {
        VStack(spacing: 4) {
            HStack(spacing: now ? 4 : 0) {
                line(before?.state == .passed, drawn: before != nil)
                mark
                line(stage.state == .passed, drawn: !last)
            }
            .frame(height: size + 6)
            VStack(spacing: 1) {
                Text(stage.title)
                    .fontWeight(now ? .semibold : .regular)
                    .strikethrough(stage.state == .skipped)
                    .lineLimit(2)
                    .minimumScaleFactor(0.8)
                if let round = stage.roundWords { Text(round).lineLimit(1).minimumScaleFactor(0.8) }
            }
            .font(.caption)
            .multilineTextAlignment(.center)
            .foregroundStyle(now ? Color.accent : Color.captionInk)
            .padding(.horizontal, 1)
        }
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(stage.spoken)
        .accessibilityIdentifier("sdui.stage.\(stage.id)")
    }

    private func line(_ passed: Bool, drawn: Bool) -> some View {
        (drawn ? (passed ? Color.captionInk : Color.faint) : Color.clear)
            .frame(maxWidth: .infinity)
            .frame(height: 1)
    }

    @ViewBuilder private var mark: some View {
        switch stage.state {
        case .passed: glyph("checkmark", .text).background(Color.surface2, in: .circle)
        case .skipped: glyph("minus", .captionInk).overlay { Circle().strokeBorder(Color.faint, style: StrokeStyle(lineWidth: 1, dash: [2, 2])) }
        case .ahead: Circle().strokeBorder(Color.captionInk, lineWidth: 1).frame(width: size, height: size)
        case .now:
            Group {
                if stage.round == nil {
                    Circle().fill(Color.accent).frame(width: size * 0.6, height: size * 0.6)
                        .frame(width: size, height: size)
                } else {
                    glyph("arrow.counterclockwise", .onAccent).background(Color.accent, in: .circle)
                }
            }
            .overlay { Circle().strokeBorder(Color.accent, lineWidth: 1).padding(stage.round == nil ? 0 : -3) }
        }
    }

    private func glyph(_ name: String, _ ink: Color) -> some View {
        Image(systemName: name)
            .font(.system(size: size * 0.5, weight: .semibold))
            .foregroundStyle(ink)
            .frame(width: size, height: size)
    }
}

/// The count of the changed files, and the list that it opens in place.
struct FileListNode: View {
    let node: SDUINode
    let context: SDUIContext

    @Environment(\.sduiInset) private var inset
    @Environment(\.dynamicTypeSize) private var typeSize

    private var id: String { node.id ?? "files" }
    private var views: SDUITimeViews { .shared }

    var body: some View {
        let list = node.fileList()
        let open = views.isOpen(id)
        VStack(alignment: .leading, spacing: 10) {
            heading(list, open: open)
            if open { rows(list) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
    }

    private func heading(_ list: SDUIFileList, open: Bool) -> some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 12))
        return layout {
            if let title = list.title {
                Text(title)
                    .fontWeight(.semibold)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityAddTraits(.isHeader)
            }
            Button { Motion.disclose { views.toggle(id) } } label: {
                HStack(spacing: 5) {
                    Text("\(Text("\(list.count) ·").foregroundStyle(Color.captionInk)) \(Text("+\(list.added)").foregroundStyle(Color.successInk)) \(Text("−\(list.removed)").foregroundStyle(Color.dangerInk))")
                        .multilineTextAlignment(.leading)
                    Image(systemName: "chevron.right")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                        .rotationEffect(.degrees(open ? 90 : 0))
                }
                .font(.subheadline)
                .monospacedDigit()
                .fixedSize(horizontal: !typeSize.isAccessibilitySize, vertical: true)
                .frame(minHeight: 44)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(list.spoken)
            .accessibilityValue(open ? "Expanded" : "Collapsed")
            .accessibilityIdentifier("sdui.files.count")
            .padding(.vertical, typeSize.isAccessibilitySize ? 0 : -10)
        }
    }

    private func rows(_ list: SDUIFileList) -> some View {
        LazyVStack(alignment: .leading, spacing: 0) {
            ForEach(Array(list.rows.enumerated()), id: \.element.id) { index, row in
                if index > 0 { Divider() }
                if let action = list.action {
                    Button { context.run { await $0.fire(node, .named(action, .string(row.id))) } } label: { FileRowView(row: row, opens: true) }
                        .buttonStyle(.plain)
                        .accessibilityHint("Opens the changes at this file")
                } else {
                    FileRowView(row: row, opens: false)
                }
            }
            if list.more > 0, let action = list.moreAction {
                Divider()
                Button { context.run { await $0.fire(node, .named(action, .null)) } } label: {
                    Text(list.showMore)
                        .foregroundStyle(Color.accent)
                        .padding(.horizontal, 14)
                        .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
                        .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("sdui.files.more")
            } else if list.rest > 0 {
                Divider()
                Text(list.notListed)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .padding(.horizontal, 14)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            }
        }
        .background(Color.surface1, in: .rect(cornerRadius: 14))
    }
}

private struct FileRowView: View {
    let row: SDUIFileRow
    let opens: Bool

    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: "doc")
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
            let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 10))
            layout {
                VStack(alignment: .leading, spacing: 2) {
                    Text(row.name)
                        .font(.callout)
                        .lineLimit(2)
                    if let folder = row.folder {
                        Text(folder)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(1)
                            .truncationMode(.head)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                VStack(alignment: typeSize.isAccessibilitySize ? .leading : .trailing, spacing: 2) {
                    HStack(spacing: 5) {
                        Text("+\(row.added)").foregroundStyle(Color.successInk)
                        Text("−\(row.removed)").foregroundStyle(Color.dangerInk)
                    }
                    .font(.subheadline)
                    .monospacedDigit()
                    if let status = row.status {
                        Text(status)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    }
                }
                .fixedSize()
            }
            if opens {
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.faint)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
        .frame(maxWidth: .infinity, minHeight: 52, alignment: .leading)
        .contentShape(.rect)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(row.spoken)
        .accessibilityIdentifier("sdui.files.row")
    }
}

/// Rows that open in place, drawn as one card.
struct FoldsCard: View {
    let node: SDUINode
    let context: SDUIContext

    @Environment(\.sduiInset) private var inset

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(node.identifiedChildren.enumerated()), id: \.element.id) { index, group in
                if index > 0 { Divider() }
                if let row = group.node.children.first, let item = row.items().first {
                    Button { context.run { await $0.select(row, item.id) } } label: { head(item) }
                        .buttonStyle(.plain)
                        .accessibilityValue(opened(group.node) ? "Expanded" : "Collapsed")
                        .accessibilityIdentifier("sdui.fold.\(item.id)")
                    if opened(group.node) {
                        VStack(alignment: .leading, spacing: 16) {
                            ForEach(body(of: group.node)) { part($0.node) }
                        }
                        .environment(\.sduiInset, 0)
                        .padding(.horizontal, 16)
                        .padding(.bottom, 16)
                    }
                }
            }
        }
        .background(Color.surface1, in: .rect(cornerRadius: 16))
        .clipShape(.rect(cornerRadius: 16))
        .padding(.horizontal, inset)
    }

    private func body(of group: SDUINode) -> [SDUIChild] {
        let parts = Array(group.identifiedChildren.dropFirst())
        guard parts.count == 1, let all = parts.first?.node, all.type == "stack", all.string("direction") != "horizontal" else { return parts }
        return all.identifiedChildren
    }

    @ViewBuilder private func part(_ node: SDUINode) -> some View {
        if node.type == "form", node.props["folded"]?.objectValue != nil {
            FloatingPost(form: node, context: context, inline: true)
        } else {
            SDUINodeView(node: node, context: context)
        }
    }

    private func opened(_ group: SDUINode) -> Bool { group.children.count > 1 }

    private func head(_ item: SDUIItem) -> some View {
        HStack(spacing: 14) {
            Image(systemName: item.icon ?? "chevron.right")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Color.captionInk)
                .frame(width: 14)
            Text(item.label)
                .fontWeight(item.icon == "chevron.down" ? .semibold : .regular)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let detail = item.detail {
                Text(detail)
                    .foregroundStyle(Color.captionInk)
                    .monospacedDigit()
                    .multilineTextAlignment(.trailing)
            }
        }
        .padding(.horizontal, 16)
        .frame(maxWidth: .infinity, minHeight: 50)
        .contentShape(.rect)
    }
}

/// The epic of a card, on the tile and in the bar.
struct EpicLink: View {
    let epic: SDUIEpicLink

    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    var body: some View {
        Button { navigation?.open(epic) } label: {
            Text(epic.label)
                .monospacedDigit()
                .underline()
                .foregroundStyle(Color.accent)
                .fixedSize()
                .padding(.vertical, 12)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .padding(.vertical, -12)
        .accessibilityLabel("Open \(epic.label)")
        .accessibilityIdentifier("sdui.epic")
    }
}

extension AppNavigation {
    /// The activity of an epic names its page. Any device opens it without a round trip.
    func open(_ epic: SDUIEpicLink) {
        guard let page = PagePush.page(of: epic.activity, section: FactoryPluginInfo.id) else { return }
        push(.section(id: FactoryPluginInfo.id, item: page))
    }
}

/// The one who works on the card. The whole row opens the session.
struct SessionRow: View {
    let name: String
    let icon: String?
    let opens: String

    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4)) : AnyLayout(HStackLayout(spacing: 12))
        layout {
            HStack(spacing: 10) {
                if let icon { Image(systemName: icon) }
                Text(name).fontWeight(.semibold)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            HStack(spacing: 8) {
                Text(opens)
                Image(systemName: "arrow.up.right").font(.subheadline)
            }
            .foregroundStyle(Color.accent)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: !typeSize.isAccessibilitySize, vertical: true)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 53)
        .background(Color.surface1, in: .rect(cornerRadius: 17))
        .contentShape(.rect(cornerRadius: 17))
    }
}
