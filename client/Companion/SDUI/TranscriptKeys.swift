import SwiftUI
import CompanionKit
import ClubmateProtocol

extension EnvironmentValues {
    @Entry var transcriptActive = false
    @Entry var transcriptMark: String?
}

extension View {
    func blockMark(_ id: String, selected: String?) -> some View {
        overlay(alignment: .leading) {
            if selected == id { CursorBarMark(id: id).offset(x: 12).allowsHitTesting(false) }
        }
    }
}

struct TranscriptJump: Equatable {
    let older: Bool
    let boundary: String
}

final class TranscriptPage {
    weak var scroll: UIScrollView?
}

struct TranscriptViewport: UIViewRepresentable {
    let page: TranscriptPage
    func makeUIView(context: Context) -> UIView { UIView() }
    func updateUIView(_ view: UIView, context: Context) {
        DispatchQueue.main.async {
            page.scroll = sequence(first: view.superview, next: { $0?.superview }).compactMap { $0 as? UIScrollView }.first
        }
    }
}

extension TranscriptNode {
    var blocks: [TranscriptBlock] {
        guard active else { return [] }
        var result: [TranscriptBlock] = []
        func add(_ child: SDUIChild, parent: String? = nil) {
            let item = child.node
            let tool = item.type == "toolCard"
            let thought = item.string("role") == "thought"
            let plan = item.type == "plan"
            let folds = tool || thought || plan || item.props["handoff"] != nil
            let open = folds && FoldStore.shared.isOpen(child.id, thought && item.bool("open") == true, scope: scope)
            result.append(TranscriptBlock(id: child.id, kind: tool ? .action : thought ? .thought : plan ? .plan : .answer,
                                          folds: folds, expanded: open, parent: parent))
        }
        for part in parts {
            switch part {
            case .node(let child): add(child)
            case .tools(let cards):
                let rows = ToolGroupRows(cards, group: part.id, preview: preview)
                let open = FoldStore.shared.isOpen(rows.id, false, scope: scope)
                let block = TranscriptBlock(id: rows.id, kind: .actions, folds: true, expanded: open)
                if rows.headed { result.append(block) }
                for card in rows.shown(open) { add(card, parent: rows.folds ? rows.id : nil) }
                if !rows.headed, rows.folds { result.append(block) }
            }
        }
        return result
    }

    func follow(_ old: [TranscriptBlock], _ new: [TranscriptBlock], proxy: ScrollViewProxy) {
        guard active, !new.isEmpty else { jump = nil; cursor = nil; return }
        // Select a newly loaded block only when it belongs to the rendered list.
        // Otherwise normal tail following treats it as an unknown cursor.
        if let jump {
            seek(jump.older, in: new, proxy)
            return
        }
        let change = TranscriptCursor.follow(cursor, from: old, to: new)
        cursor = change.cursor
        if change.follows, let cursor { proxy.scrollTo(cursor, anchor: .bottom) }
        if change.newer > 0 { keyboard?.newer += change.newer }
    }

    func key(_ key: DecisionKey, proxy: ScrollViewProxy) -> Bool {
        guard active, let keyboard, let panes, navigation.menu.live.keys?.scope.hasPrefix((seat?.drawn?.chatSession ?? "") + "|") == true else { return false }
        if key.modifiers == .command, key.text == "c" {
            if let cursor, let markdown = markdown(cursor), !markdown.isEmpty { UIPasteboard.general.string = markdown }
            return true
        }
        guard key.bare else { return false }
        let shift = key.modifiers.contains(.shift)
        let text = shift ? (key.text == "/" ? "?" : key.text.uppercased()) : key.text
        if keyboard.leader {
            keyboard.leader = false
            guard let jump = TranscriptLeader.resolve(text) else { return true }
            switch jump {
            case .first: step(.first, proxy)
            case .tree: panes.go(.left)
            case .composer: panes.go(.down)
            default: navigation.jumpSession(jump)
            }
            return true
        }
        let arrows: [String: TranscriptArrow] = ["\u{f700}": .up, "\u{f701}": .down, "\u{f702}": .left, "\u{f703}": .right, "\r": .enter, " ": .space]
        guard let press = TranscriptPress.resolve(text, arrow: arrows[text], shift: shift) else { return false }
        switch press {
        case .leader: keyboard.leader = true
        case .help: keyboard.showHelp = true
        case .type: panes.go(.down)
        case .step(let move): step(move, proxy)
        case .answer(let choice): keyboard.respond(choice)
        case .page(let direction):
            jump = nil
            if let scroll = page.scroll {
                let top = -scroll.adjustedContentInset.top
                let bottom = scroll.contentSize.height - scroll.bounds.height + scroll.adjustedContentInset.bottom
                // The chat goes on under the bar and the field, so a page is only what stands between them.
                let page = scroll.bounds.inset(by: scroll.adjustedContentInset).height
                let y = scroll.contentOffset.y + CGFloat(direction) * page * 0.9
                scroll.setContentOffset(CGPoint(x: 0, y: max(top, min(bottom, y))), animated: false)
            }
        }
        return true
    }

    private func seek(_ older: Bool, in rows: [TranscriptBlock], _ proxy: ScrollViewProxy) {
        guard let id = (older ? rows.first : rows.last)?.id else { return }
        cursor = id
        if !older { keyboard?.newer = 0 }
        if node.bool(older ? "hasBefore" : "hasAfter") == true,
           let boundary = (older ? node.children.first : node.children.last)?.id {
            jump = TranscriptJump(older: older, boundary: boundary)
        } else {
            jump = nil
            if older, node.bool("top") == true, let list = node.id { seat?.send(list, "expand", nil) }
        }
        proxy.scrollTo(id, anchor: older ? .top : .bottom)
    }

    private func step(_ step: TranscriptStep, _ proxy: ScrollViewProxy) {
        jump = nil
        let rows = blocks
        guard let command = TranscriptCursor.resolve(step, cursor: cursor, in: rows) else { return }
        switch command {
        case .cursor(let id): cursor = id
        case .bottom: return seek(false, in: rows, proxy)
        case .top: return seek(true, in: rows, proxy)
        case .expand(let id):
            FoldStore.shared.set(id, true, scope: scope)
            // The row of a wide group stands under its calls: the page stays where they open.
            if preview > 0, rows.contains(where: { $0.id == id && $0.kind == .actions }) { return }
        case .collapse(let id, let next):
            cursor = next
            FoldStore.shared.set(id, false, scope: scope)
        case .press: return
        }
        if let cursor { proxy.scrollTo(cursor, anchor: .center) }
    }

    private func markdown(_ id: String) -> String? {
        func content(_ item: SDUINode) -> String {
            if item.type == "toolCard" {
                let title = "**" + (item.string("title") ?? "") + "**"
                guard let text = item.props["body"]?["text"]?.stringValue, !text.isEmpty else { return title }
                return title + "\n\n```\n" + text + "\n```"
            }
            if let entries = item.props["entries"]?.arrayValue {
                return entries.compactMap { $0["content"]?.stringValue }.map { "- " + $0 }.joined(separator: "\n")
            }
            return item.string("text") ?? item.string("title") ?? ""
        }
        for part in parts {
            if case .tools(let cards) = part, id == ToolGroupRows(cards, group: part.id, preview: preview).id { return cards.map { content($0.node) }.joined(separator: "\n\n") }
        }
        return node.identifiedChildren.first { $0.id == id }.map { content($0.node) }
    }
}
