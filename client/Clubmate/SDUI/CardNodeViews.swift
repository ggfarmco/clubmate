import SwiftUI

import ClubmateKit

/// The stages a card goes through. They take as many rows as the width needs.
struct StagesNodeView: View {
    let node: SDUINode

    @State private var width: CGFloat = 0
    @Environment(\.theme) private var theme

    var body: some View {
        let stages = node.stages()
        let fit = width > 0 ? max(1, Int(width / (theme.uiSize * 6.5))) : stages.count
        let rows = SDUIStage.rows(stages, fit: fit)
        VStack(spacing: theme.spacing.xl) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                HStack(alignment: .top, spacing: 0) {
                    ForEach(Array(row.enumerated()), id: \.element.id) { index, stage in
                        StageMark(stage: stage, before: index == 0 ? nil : row[index - 1], last: index == row.count - 1)
                            .testNode("\(node.id ?? "stages")/\(stage.id)", role: "text", label: stage.spoken)
                    }
                    ForEach(row.count ..< max(row.count, rows[0].count), id: \.self) { _ in
                        Color.clear.frame(maxWidth: .infinity, maxHeight: 1)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, theme.spacing.l)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Stages")
    }
}

/// A stage is narrow, and the Mac breaks a long word with no hyphen. Soft hyphens give it the places.
enum StageTitle {
    private static let longest = 9
    private static let edge = 3

    static func hyphenated(_ title: String) -> String {
        title.split(separator: " ", omittingEmptySubsequences: false).map { word($0) }.joined(separator: " ")
    }

    private static func word(_ word: Substring) -> String {
        let plain = String(word)
        let length = (plain as NSString).length
        let cyrillic = plain.unicodeScalars.contains { (0x400...0x4FF).contains($0.value) }
        let locale = Locale(identifier: cyrillic ? "ru" : "en_US") as CFLocale
        guard word.count > longest, CFStringIsHyphenationAvailableForLocale(locale) else { return plain }
        let marked = NSMutableString(string: plain)
        var at = length - edge + 1
        while true {
            at = CFStringGetHyphenationLocationBeforeIndex(plain as CFString, at, CFRange(location: 0, length: length), 0, locale, nil)
            guard at != kCFNotFound, at >= edge else { return marked as String }
            marked.insert("\u{AD}", at: at)
        }
    }
}

private struct StageMark: View {
    let stage: SDUIStage
    let before: SDUIStage?
    let last: Bool

    @Environment(\.theme) private var theme

    private var size: CGFloat { theme.uiSize * 1.4 }
    private var now: Bool { stage.state == .now }

    var body: some View {
        VStack(spacing: theme.spacing.s) {
            HStack(spacing: now ? theme.spacing.s : 0) {
                line(before?.state == .passed, drawn: before != nil)
                mark
                line(stage.state == .passed, drawn: !last)
            }
            .frame(height: size + theme.spacing.m)
            VStack(spacing: theme.spacing.xs) {
                Text(StageTitle.hyphenated(stage.title))
                    .font(now ? theme.uiSmallStrong : theme.uiSmall)
                    .strikethrough(stage.state == .skipped)
                    .lineLimit(2)
                    .truncationMode(.label)
                if let round = stage.roundWords {
                    Text(round).font(theme.uiSmall)
                }
            }
            .multilineTextAlignment(.center)
            .foregroundStyle(now ? theme.accentInk : theme.muted)
            .padding(.horizontal, theme.spacing.xs)
        }
        .frame(maxWidth: .infinity)
        .help(stage.title)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(stage.spoken)
    }

    private func line(_ passed: Bool, drawn: Bool) -> some View {
        (drawn ? (passed ? theme.faint : theme.borderStrong) : Color.clear)
            .frame(maxWidth: .infinity)
            .frame(height: 1)
    }

    @ViewBuilder private var mark: some View {
        switch stage.state {
        case .passed: glyph("checkmark", theme.foreground).background(theme.surface3, in: .circle)
        case .skipped: glyph("minus", theme.muted).overlay { Circle().strokeBorder(theme.faint, style: StrokeStyle(lineWidth: 1, dash: [2, 2])) }
        case .ahead: Circle().strokeBorder(theme.faint, lineWidth: 1).frame(width: size, height: size)
        case .now:
            Group {
                if stage.round == nil {
                    Circle().fill(theme.accent).frame(width: size * 0.6, height: size * 0.6)
                        .frame(width: size, height: size)
                } else {
                    glyph("arrow.counterclockwise", theme.onAccent).background(theme.accent, in: .circle)
                }
            }
            .overlay { Circle().strokeBorder(theme.accent, lineWidth: 1).padding(stage.round == nil ? 0 : -theme.spacing.xs) }
        }
    }

    private func glyph(_ name: String, _ ink: Color) -> some View {
        Image(systemName: name)
            .font(theme.glyph)
            .foregroundStyle(ink)
            .frame(width: size, height: size)
    }
}

/// The count of the changed files, and the list that it opens in place.
struct FileListNodeView: View {
    let node: SDUINode

    @State private var hovering = false
    @State private var width: CGFloat = 0
    @FocusState private var focused: Bool
    @Environment(FactoryViews.self) private var windowViews: FactoryViews?
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    private var id: String { node.id ?? "files" }
    private var times: SDUITimeViews { windowViews?.times ?? .shared }

    var body: some View {
        let list = node.fileList()
        let open = times.isOpen(id)
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                if let title = list.title {
                    Text(title)
                        .font(theme.strong)
                        .foregroundStyle(theme.text2)
                        .lineLimit(1)
                }
                Spacer(minLength: theme.spacing.m)
                count(list, open: open)
            }
            if open { rows(list) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
    }

    private func count(_ list: SDUIFileList, open: Bool) -> some View {
        Button { Motion.disclose { times.toggle(id) } } label: {
            HStack(spacing: theme.spacing.s) {
                DisclosureChevron(expanded: open)
                Text("\(list.count) ·").font(theme.uiSmall)
                ChangeCounts(changes: SDUIChanges(added: list.added, removed: list.removed))
            }
            .foregroundStyle(hovering ? theme.foreground : theme.muted)
            .contentShape(.rect)
            .overlay {
                if focused { RoundedRectangle(cornerRadius: theme.radius.s).stroke(theme.accent, lineWidth: theme.focusRing).padding(-theme.spacing.xs) }
            }
        }
        .buttonStyle(.plain)
        .focusable(interactions: .activate)
        .focusEffectDisabled()
        .focused($focused)
        .onHover { hovering = $0 }
        .accessibilityLabel(list.spoken)
        .accessibilityValue(open ? "Open" : "Closed")
        .testNode(id + "/count", role: open ? "open" : "closed", label: list.count)
    }

    private func rows(_ list: SDUIFileList) -> some View {
        let widest = (added: list.rows.map(\.added).max() ?? 0, removed: list.rows.map(\.removed).max() ?? 0)
        return LazyVStack(alignment: .leading, spacing: 0) {
            theme.border.frame(height: 1)
            ForEach(list.rows) { row in
                FileRowView(row: row, widest: widest, wide: width >= theme.uiSize * 44, open: list.action.map { action in { dispatch(node, .named(action, .string(row.id))) } })
                    .testNode("\(id)/\(row.id)", role: "button", label: row.spoken)
                theme.border.frame(height: 1)
            }
            if list.more > 0, let action = list.moreAction {
                Button { dispatch(node, .named(action, .null)) } label: {
                    Text(list.showMore)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.accentInk)
                        .frame(maxWidth: .infinity, minHeight: theme.rowHeight, alignment: .leading)
                        .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .padding(.horizontal, theme.spacing.s)
                .testNode(id + "/more", role: "button", label: list.showMore)
            } else if list.rest > 0 {
                Text(list.notListed)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .frame(minHeight: theme.rowHeight)
                    .padding(.horizontal, theme.spacing.s)
            }
        }
    }
}

private struct FileRowView: View {
    let row: SDUIFileRow
    let widest: (added: Int, removed: Int)
    let wide: Bool
    let open: (() -> Void)?

    @State private var hovering = false
    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme

    var body: some View {
        if let open {
            Button(action: open) { line }
                .buttonStyle(.plain)
                .focusable(interactions: .activate)
                .focusEffectDisabled()
                .focused($focused)
                .onHover { hovering = $0 }
                .help(row.help ?? path)
                .accessibilityLabel(row.spoken)
                .accessibilityHint("Opens the changes at this file")
        } else {
            line
                .help(row.help ?? path)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(row.spoken)
        }
    }

    private var path: String { [row.folder, row.name].compactMap(\.self).joined(separator: "/") }

    private var line: some View {
        HStack(spacing: theme.spacing.m) {
            Image(systemName: "doc")
                .font(theme.glyph)
                .foregroundStyle(theme.muted)
                .accessibilityHidden(true)
            if wide {
                name.frame(width: theme.uiSize * 21, alignment: .leading)
                folder
            } else {
                VStack(alignment: .leading, spacing: 0) {
                    name
                    folder
                }
            }
            Spacer(minLength: 0)
            if let status = row.status {
                Text(status)
                    .foregroundStyle(theme.muted)
                    .fixedSize()
            }
            number("+", row.added, widest.added, theme.successInk)
            number("−", row.removed, widest.removed, theme.dangerInk)
            if open != nil {
                Image(systemName: "chevron.right")
                    .font(theme.glyph)
                    .foregroundStyle(theme.faint)
                    .accessibilityHidden(true)
            }
        }
        .font(theme.uiSmall)
        .padding(.horizontal, theme.spacing.s)
        .padding(.vertical, theme.spacing.xs)
        .frame(maxWidth: .infinity, minHeight: theme.rowHeight, alignment: .leading)
        .background(hovering ? theme.hover : .clear)
        .overlay {
            if focused { Rectangle().strokeBorder(theme.accent, lineWidth: theme.focusRing) }
        }
        .contentShape(.rect)
    }

    private var name: some View {
        Text(row.name)
            .foregroundStyle(theme.foreground)
            .lineLimit(1)
            .truncationMode(.middle)
    }

    @ViewBuilder private var folder: some View {
        if let folder = row.folder {
            Text(folder)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .truncationMode(.path)
        }
    }

    /// The numbers of all rows end at one edge.
    private func number(_ sign: String, _ value: Int, _ widest: Int, _ ink: Color) -> some View {
        Text("\(sign)\(widest)")
            .hidden()
            .overlay(alignment: .trailing) { Text("\(sign)\(value)").foregroundStyle(ink).fixedSize() }
            .monospacedDigit()
            .fixedSize()
    }
}
