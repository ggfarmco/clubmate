import SwiftUI

import CompanionKit

struct GridRows: View {
    let node: SDUINode
    let press: (String) -> Void

    @State private var width: CGFloat = 0
    @Environment(\.sduiInScroll) private var inScroll
    @Environment(\.sduiInset) private var inset

    private static let columnsFrom: CGFloat = 680
    private static let side: CGFloat = 16

    private struct Card: Identifiable {
        let id: String
        let heading: SDUIItem?
        let blocks: [[SDUIGridLine]]
    }

    private var groups: [Card] {
        var groups: [Card] = []
        for block in SDUIGridLine.blocks(SDUIGridLine.lines(node.items())) {
            let first = block[0].items[0]
            if first.section || groups.isEmpty {
                groups.append(Card(id: first.id, heading: first.section ? first : nil, blocks: first.section ? [] : [block]))
            } else if let last = groups.last {
                groups[groups.count - 1] = Card(id: last.id, heading: last.heading, blocks: last.blocks + [block])
            }
        }
        return groups
    }

    var body: some View {
        if inScroll {
            content
        } else {
            ScrollView { content.padding(.vertical, 12) }
                .environment(\.sduiInScroll, true)
        }
    }

    private var content: some View {
        VStack(alignment: .leading, spacing: 20) {
            ForEach(groups) { group in
                VStack(alignment: .leading, spacing: 8) {
                    if let heading = group.heading {
                        Text(heading.label)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(Color.captionInk)
                            .padding(.horizontal, inset + 6)
                            .accessibilityAddTraits(.isHeader)
                    }
                    if !group.blocks.isEmpty {
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(Array(group.blocks.enumerated()), id: \.element[0].id) { index, block in
                                if index > 0 { Divider() }
                                GridBlock(lines: block, room: width >= Self.columnsFrom ? width - 2 * (inset + Self.side) : nil, press: press)
                            }
                        }
                        .padding(.horizontal, Self.side)
                        .background(Color.surface1, in: .rect(cornerRadius: 22))
                        .padding(.horizontal, inset)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .environment(\.rowFaintInk, .faint)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
    }
}

private struct GridBlock: View {
    let lines: [SDUIGridLine]
    let room: CGFloat?
    let press: (String) -> Void

    var body: some View {
        let first = lines[0].items[0]
        if first.grid?.wide == true {
            GridButton(item: first, press: press) { GridChoice(item: first) }
        } else if first.grid?.change == nil {
            GridPerson(item: first, press: press)
                .padding(.vertical, 8)
        } else if let room {
            wide(first, room)
                .padding(.vertical, 8)
        } else {
            narrow(first)
                .padding(.vertical, 8)
        }
    }

    private var people: [SDUIGridLine] { lines.filter { $0[1] != nil } }
    private var notes: [SDUIItem] { lines.compactMap { $0[0] }.filter { $0.grid?.still == true || $0.grid?.links == true } }

    @ViewBuilder private func foot(_ item: SDUIItem) -> some View {
        if item.grid?.links == true {
            GridButton(item: item, press: press) { GridChoice(item: item) }
        } else {
            GridNote(item: item)
        }
    }

    private func narrow(_ role: SDUIItem) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                GridRoleTitle(item: role)
                Spacer(minLength: 0)
                if role.grid?.acts != false { GridChange(item: role, press: press) }
            }
            ForEach(people) { line in
                if let person = line[1] {
                    if let lead = person.grid?.lead { GridLead(text: lead) }
                    if let action = line[2] {
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 12) {
                                GridPerson(item: person, press: press)
                                    .frame(minWidth: 150)
                                GridAssign(item: action, press: press)
                            }
                            VStack(alignment: .leading, spacing: 4) {
                                GridPerson(item: person, press: press)
                                GridAssign(item: action, press: press)
                                    .padding(.leading, GridMetrics.text)
                            }
                        }
                    } else {
                        GridPerson(item: person, press: press)
                    }
                }
            }
            ForEach(notes) { foot($0) }
        }
    }

    private func wide(_ role: SDUIItem, _ room: CGFloat) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .top, spacing: 16) {
                VStack(alignment: .leading, spacing: 0) {
                    GridRoleTitle(item: role)
                        .padding(.top, 8)
                    if role.grid?.acts != false { GridChange(item: role, press: press) }
                }
                .frame(width: room * 0.25, alignment: .leading)
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(people) { line in
                        if let person = line[1] {
                            if let lead = person.grid?.lead { GridLead(text: lead) }
                            HStack(alignment: .top, spacing: 16) {
                                GridPerson(item: person, showsNow: false, press: press)
                                    .frame(width: room * 0.36, alignment: .leading)
                                Group {
                                    if let action = line[2] {
                                        GridAssign(item: action, press: press)
                                    } else {
                                        GridNowLines(now: person.grid?.now ?? [])
                                            .padding(.top, 8)
                                    }
                                }
                                .frame(maxWidth: .infinity, alignment: .leading)
                            }
                        }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            ForEach(notes) { foot($0) }
        }
    }
}

private enum GridMetrics {
    static let icon: CGFloat = 28
    static let gap: CGFloat = 10
    static let text = icon + gap
}

private struct GridButton<Label: View>: View {
    let item: SDUIItem
    let press: (String) -> Void
    @ViewBuilder let label: Label

    var body: some View {
        Button { press(item.id) } label: {
            label
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(item.spoken)
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("grid." + item.id)
    }
}

private struct GridRoleTitle: View {
    let item: SDUIItem

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(item.grid?.label ?? item.label)
                .font(.headline)
            if let detail = item.grid?.detail {
                Text(detail)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

private struct GridChange: View {
    let item: SDUIItem
    let press: (String) -> Void

    var body: some View {
        Button { press(item.id) } label: {
            Text(item.grid?.change ?? "")
                .foregroundStyle(.tint)
                .frame(minWidth: 44, minHeight: 44, alignment: .leading)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .fixedSize()
        .accessibilityLabel([item.grid?.change, item.grid?.label ?? item.label].compactMap { $0 }.joined(separator: " "))
        .accessibilityIdentifier("grid." + item.id)
    }
}

private struct GridAssign: View {
    let item: SDUIItem
    let press: (String) -> Void

    var body: some View {
        Button { press(item.id) } label: {
            Text(item.grid?.label ?? item.label)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.tint)
                .padding(.horizontal, 14)
                .frame(minHeight: 44)
                .background(Color.accentWash, in: .capsule)
                .contentShape(.capsule)
        }
        .buttonStyle(.plain)
        .fixedSize()
        .accessibilityLabel(item.spoken)
        .accessibilityIdentifier("grid." + item.id)
    }
}

private struct GridLead: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .padding(.top, 8)
            .accessibilityHidden(true)
    }
}

private struct GridPerson: View {
    let item: SDUIItem
    var showsNow = true
    let press: (String) -> Void

    var body: some View {
        if item.grid?.acts == false {
            content
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(item.spoken)
        } else {
            GridButton(item: item, press: press) { content }
        }
    }

    private var content: some View {
        HStack(alignment: .top, spacing: GridMetrics.gap) {
            if let avatar = item.avatar {
                AvatarView(avatar: avatar)
            } else if let icon = item.icon {
                Image(systemName: icon)
                    .font(.title3)
                    .foregroundStyle(Color.captionInk)
                    .frame(width: GridMetrics.icon)
                    .padding(.top, 2)
            }
            VStack(alignment: .leading, spacing: 2) {
                name
                if let detail = item.grid?.detail {
                    Text(detail)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
                if showsNow, let now = item.grid?.now, !now.isEmpty {
                    GridNowLines(now: now)
                        .padding(.top, 4)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, 4)
    }

    private var name: Text {
        let label = Text(item.grid?.label ?? item.label).foregroundStyle(Color.tone(item.tone) ?? .primary)
        guard item.grid?.acts != false else { return label }
        let chevron = Text(Image(systemName: "chevron.right")).font(.footnote.weight(.semibold)).foregroundStyle(Color.faint)
        return Text("\(label)\u{00A0} \(chevron)")
    }
}

struct AvatarView: View {
    let avatar: SDUIAvatar

    private var colour: Color { MacColour(token: avatar.colour).color }

    var body: some View {
        Text(avatar.text)
            .font(.system(size: 14, weight: .semibold))
            .foregroundStyle(colour)
            .frame(width: GridMetrics.icon, height: GridMetrics.icon)
            .background(Circle().fill(colour.opacity(0.22)))
            .accessibilityHidden(true)
    }
}

private struct GridChoice: View {
    let item: SDUIItem

    private var links: Bool { item.grid?.links == true }

    var body: some View {
        HStack(spacing: 12) {
            if let icon = item.icon {
                Image(systemName: icon)
                    .font(.title3)
                    .foregroundStyle(Color.tone(item.tone) ?? Color.captionInk)
                    .frame(width: GridMetrics.icon)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(item.grid?.label ?? item.label)
                if let detail = item.grid?.detail {
                    Text(detail)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(links ? 2 : nil)
                }
                if links, let now = item.grid?.now.first {
                    Text(now.text)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            if links {
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.faint)
            } else if let now = item.grid?.now.first {
                Text(now.text)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .multilineTextAlignment(.trailing)
            }
        }
        .padding(.vertical, 8)
        .frame(minHeight: 52)
    }
}

private struct GridNote: View {
    let item: SDUIItem

    var body: some View {
        let now = item.grid?.now.first
        let name = item.grid?.label ?? item.label
        GridNowLabel(
            text: [name, now?.text, now?.detail].compactMap { $0 }.joined(separator: SDUIItem.separator),
            detail: nil, icon: now == nil ? item.icon : now?.icon, tone: now?.tone ?? "neutral", lines: nil
        )
        .font(.footnote)
        .padding(.vertical, 4)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(item.spoken)
    }
}

private struct GridNowLines: View {
    let now: [SDUIGridNow]

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(now.enumerated()), id: \.offset) { _, line in
                GridNowLabel(text: line.text, detail: line.detail, icon: line.icon, tone: line.tone, lines: 2)
            }
        }
        .font(.subheadline)
        .accessibilityHidden(true)
    }
}

private struct GridNowLabel: View {
    let text: String
    let detail: String?
    let icon: String?
    let tone: String?
    let lines: Int?

    private var alert: Color? { Color.stateTone(tone) }
    private var ink: Color { alert ?? (tone == "neutral" ? .captionInk : .primary) }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            if let icon {
                Image(systemName: icon)
                    .foregroundStyle(Color.tone(tone) ?? Color.captionInk)
            }
            words
                .lineLimit(lines)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var words: Text {
        let head = Text(text).foregroundStyle(ink)
        let rest = Text(detail.map { SDUIItem.separator + $0 } ?? "").foregroundStyle(alert ?? Color.captionInk)
        return Text("\(head)\(rest)")
    }
}
