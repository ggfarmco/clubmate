import CoreGraphics
import Foundation

import ClubmateProtocol

public enum TerminalMove: Equatable, Sendable {
    case shown(PartID)
    case hidden
    case fill(PartID)
    case refused(ContainerNote)
}

public enum PartMove: Equatable, Sendable {
    case swap(PartID)
    case edge(PartID, Direction)
    case tab(Int)
    case newTab
    case pad
    case padOf(Int)

    public var part: PartID? {
        switch self {
        case .swap(let id), .edge(let id, _): id
        case .tab, .newTab, .pad, .padOf: nil
        }
    }
}

public enum ContainerRules {
    public static let tabLimit = Container.tabLimit
    public static let partLimit = Container.partLimit

    public static func newTab(_ container: Container) -> (Container, ContainerNote?) {
        guard container.tabs.count < tabLimit else { return (container, .tabLimit) }
        var next = container
        next.tabs.append(next.makeTab())
        next.front = next.tabs.count - 1
        return (next, nil)
    }

    public static func closeTab(_ container: Container, index: Int) -> (Container, ContainerNote?) {
        guard container.tabs.indices.contains(index) else { return (container, nil) }
        var next = container
        if next.tabs.count == 1 {
            next.tabs = [next.makeTab()]
            next.front = 0
            return (next, nil)
        }
        next.tabs.remove(at: index)
        if index == container.front {
            next.front = max(index - 1, 0)
        } else if index < container.front {
            next.front = container.front - 1
        }
        return (next, nil)
    }

    public static func goToTab(_ container: Container, _ index: Int) -> (Container, ContainerNote?) {
        guard container.tabs.indices.contains(index) else { return (container, nil) }
        var next = container
        next.front = index
        return (next, nil)
    }

    public static func pickTab(_ container: Container, _ index: Int, pad: Bool) -> (Container, ContainerNote?) {
        guard container.tabs.indices.contains(index) else { return (container, nil) }
        if pad, index == container.front { return togglePad(container) }
        var next = container
        next.front = index
        guard pad, !next.padShown else {
            next.padShown = pad
            return (next, nil)
        }
        return togglePad(next)
    }

    public static func tabIndex(key: Int, count: Int) -> Int? {
        guard count > 0, (1...9).contains(key) else { return nil }
        if key == 9 { return count - 1 }
        return key <= count ? key - 1 : nil
    }

    public static func tabKey(index: Int, count: Int) -> Int? {
        guard (0..<count).contains(index) else { return nil }
        return index < 8 ? index + 1 : index == count - 1 ? 9 : nil
    }

    public static func stepTab(_ container: Container, by delta: Int) -> (Container, ContainerNote?) {
        let count = container.tabs.count
        return goToTab(container, ((container.front + delta) % count + count) % count)
    }

    public static func moveTab(_ container: Container, from: Int, to: Int) -> (Container, ContainerNote?) {
        guard container.tabs.indices.contains(from), container.tabs.indices.contains(to), from != to else { return (container, nil) }
        var next = container
        let frontID = container.tabs[container.front].id
        next.tabs.insert(next.tabs.remove(at: from), at: to)
        next.front = next.tabs.firstIndex { $0.id == frontID } ?? 0
        return (next, nil)
    }

    public static func split(_ container: Container, _ axis: Axis) -> (Container, ContainerNote?) {
        let layout = container.active
        guard layout.parts.count < partLimit else { return (container, .partLimit) }
        return (splitting(container, axis), nil)
    }

    private static func splitting(_ container: Container, _ axis: Axis) -> Container {
        var next = container
        var layout = next.active
        layout.zoom = nil
        let created = Part(id: next.makePartID())
        guard let root = layout.root, let target = layout.keys ?? layout.parts.first?.id, let old = root.part(target) else {
            layout.root = .part(created)
            next.active = layout
            return take(next, created.id)
        }
        layout.root = root.replacing(target, with: .split(axis: axis, ratio: 0.5, first: .part(old), second: .part(created)))
        next.active = layout
        return take(next, created.id)
    }

    public static func closePart(_ container: Container, running: (String) -> Bool = { _ in false }) -> (Container, ContainerNote?) {
        guard let keys = container.active.keysPart else { return (container, nil) }
        let next = closing(container, keys.id)
        guard next != container, let activity = keys.activity, running(activity) else { return (next, nil) }
        switch ActivityID.kind(of: activity) {
        case .nvim: return (next, .nvimRuns)
        case .terminal: return (next, .terminalRuns)
        default: return (next, nil)
        }
    }

    public static func ended(_ container: Container, _ activity: String, in part: PartID? = nil) -> (Container, ContainerNote?) {
        var next = container
        let layout = next.active
        let target = part.flatMap { id in layout.root?.part(id) }.flatMap { $0.activity == nil || $0.activity == activity ? $0.id : nil } ?? layout.holder(of: activity)?.id
        if let target { next = closing(next, target, hidesPad: false) }
        let empty = { (part: Part) in part.activity == activity ? Part(id: part.id) : part }
        for index in next.tabs.indices {
            next.tabs[index].layout.root = next.tabs[index].layout.root?.mapping(empty)
            next.tabs[index].pad.root = next.tabs[index].pad.root?.mapping(empty)
        }
        return (next, nil)
    }

    private static func closing(_ container: Container, _ id: PartID, hidesPad: Bool = true) -> Container {
        var next = container
        var layout = next.active
        guard let root = layout.root, let current = root.part(id) else { return container }
        layout.zoom = nil
        guard layout.parts.count > 1 else {
            guard current.activity != nil else {
                if hidesPad { next.padShown = false }
                return next
            }
            layout.root = root.mapping { $0.id == id ? Part(id: id) : $0 }
            next.active = layout
            return next
        }
        let keys = layout.keys == id
        let (rest, near) = root.removing(id)
        layout.root = rest
        layout.used.removeAll { $0 == id }
        next.active = layout
        guard keys, let near else { return next }
        return take(next, near)
    }

    public static func zoom(_ container: Container) -> (Container, ContainerNote?) {
        var next = container
        var layout = next.active
        guard layout.parts.count > 1, let keys = layout.keys else { return (container, nil) }
        layout.zoom = layout.zoom == nil ? keys : nil
        next.active = layout
        return (next, nil)
    }

    public static func togglePad(_ container: Container) -> (Container, ContainerNote?) {
        var next = container
        guard !next.padShown else {
            next.padShown = false
            return (next, nil)
        }
        if next.pad.root == nil {
            let id = next.makePartID()
            next.pad = PartLayout(root: .part(Part(id: id)), keys: id)
        }
        next.padShown = true
        return (next, nil)
    }

    public static func focus(_ container: Container, part: PartID) -> (Container, ContainerNote?) {
        guard container.active.root?.contains(part) == true else { return (container, nil) }
        return (take(container, part), nil)
    }

    public static func narrowStep(_ container: Container, by delta: Int) -> (Container, ContainerNote?) {
        let ids = container.active.parts.map(\.id)
        guard let keys = container.active.keys, let at = ids.firstIndex(of: keys) else { return (container, nil) }
        return (take(container, ids[min(max(at + delta, 0), ids.count - 1)]), nil)
    }

    public static func resize(_ container: Container, divider: Int, ratio: Double, in size: CGSize) -> (Container, ContainerNote?) {
        var next = container
        var layout = next.active
        guard let root = layout.root else { return (container, nil) }
        var counter = 0
        layout.root = root.settingRatio(ratio, at: divider, in: CGRect(origin: .zero, size: size), counter: &counter)
        next.active = layout
        return (next, nil)
    }

    public static func walk(_ container: Container, _ direction: Direction, frames: [PartID: CGRect], from place: Place? = nil) -> (Container, Place) {
        var next = container
        var layout = next.active
        layout.zoom = nil
        next.active = layout
        let ids = layout.parts.map(\.id)
        guard let keys = layout.keys else { return (next, .sidebar) }
        switch place ?? .part(keys) {
        case .sidebar:
            return direction == .right ? (take(next, keys), .part(keys)) : (next, .sidebar)
        case .part(let current):
            let candidates = ids.filter { $0 != current }
            guard let from = frames[current], let target = neighbour(of: from, direction, among: candidates, frames: frames) else {
                return (next, direction == .left ? .sidebar : .part(current))
            }
            return (take(next, target), .part(target))
        }
    }

    private static func neighbour(of from: CGRect, _ direction: Direction, among ids: [PartID], frames: [PartID: CGRect]) -> PartID? {
        let slack: CGFloat = 1
        var best: (id: PartID, gap: CGFloat, off: CGFloat)?
        for id in ids {
            guard let rect = frames[id] else { continue }
            let gap: CGFloat
            let overlap: CGFloat
            let off: CGFloat
            switch direction {
            case .left:
                gap = from.minX - rect.maxX
                overlap = min(from.maxY, rect.maxY) - max(from.minY, rect.minY)
                off = abs(from.midY - rect.midY)
            case .right:
                gap = rect.minX - from.maxX
                overlap = min(from.maxY, rect.maxY) - max(from.minY, rect.minY)
                off = abs(from.midY - rect.midY)
            case .up:
                gap = from.minY - rect.maxY
                overlap = min(from.maxX, rect.maxX) - max(from.minX, rect.minX)
                off = abs(from.midX - rect.midX)
            case .down:
                gap = rect.minY - from.maxY
                overlap = min(from.maxX, rect.maxX) - max(from.minX, rect.minX)
                off = abs(from.midX - rect.midX)
            }
            guard gap >= -slack, overlap > 0 else { continue }
            if let current = best, (current.gap, current.off) <= (gap, off) { continue }
            best = (id, gap, off)
        }
        return best?.id
    }

    public static func fill(_ container: Container, activity: String, in part: PartID) -> (Container, ContainerNote?) {
        var next = container
        var layout = next.active
        guard let root = layout.root, root.contains(part) else { return (container, nil) }
        layout.zoom = nil
        if let holder = layout.holder(of: activity) {
            next.active = layout
            return (take(next, holder.id), nil)
        }
        layout.root = root.mapping { $0.id == part ? Part(id: part, activity: activity) : $0 }
        next.active = layout
        let empty = { (part: Part) in part.activity == activity ? Part(id: part.id) : part }
        if next.padShown {
            next.tabs[next.front].layout.root = next.tabs[next.front].layout.root?.mapping(empty)
        } else {
            next.pad.root = next.pad.root?.mapping(empty)
        }
        return (take(next, part), nil)
    }

    public static func click(_ container: Container, activity: String, kind: ActivityKind) -> (Container, ContainerNote?) {
        if let shown = bring(container, activity) { return (shown, nil) }
        switch target(container, kind: kind) {
        case .success(let (next, part)): return fill(next, activity: activity, in: part)
        case .failure(let note): return (container, note)
        }
    }

    public static func bring(_ container: Container, _ activity: String) -> Container? {
        if let holder = container.active.holder(of: activity) { return take(endingZoom(container), holder.id) }
        guard let holder = other(container).holder(of: activity) else { return nil }
        var next = container
        next.padShown.toggle()
        return take(endingZoom(next), holder.id)
    }

    public static func target(_ container: Container, kind: ActivityKind) -> Result<(Container, PartID), ContainerNote> {
        let layout = container.active
        if let keys = layout.keysPart, keys.activity == nil || fits(keys.activity, kind) { return .success((endingZoom(container), keys.id)) }
        if let part = lastHeld(layout, kind) { return .success((endingZoom(container), part)) }
        if let part = lastHeld(other(container), kind) {
            var next = container
            next.padShown.toggle()
            return .success((endingZoom(next), part))
        }
        if reading(kind), container.padShown {
            var next = container
            next.padShown = false
            return place(next, .right)
        }
        return place(container, kind == .terminal ? .down : .right)
    }

    private static func place(_ container: Container, _ axis: Axis) -> Result<(Container, PartID), ContainerNote> {
        let layout = container.active
        if let empty = layout.keysPart?.activity == nil ? layout.keysPart : layout.parts.first(where: { $0.activity == nil }) {
            return .success((endingZoom(container), empty.id))
        }
        guard layout.parts.count < partLimit else { return .failure(.partLimit) }
        let next = splitting(container, axis)
        return .success((next, next.active.keys ?? ""))
    }

    private static func other(_ container: Container) -> PartLayout {
        container.padShown ? container.tabs[container.front].layout : container.pad
    }

    private static func lastHeld(_ layout: PartLayout, _ kind: ActivityKind) -> PartID? {
        let held = layout.parts.filter { fits($0.activity, kind) }.map(\.id)
        return layout.used.first(where: held.contains) ?? held.first
    }

    private static func reading(_ kind: ActivityKind) -> Bool {
        kind == .session || kind == .page
    }

    private static func fits(_ activity: String?, _ kind: ActivityKind) -> Bool {
        guard let activity else { return false }
        let own = ActivityID.kind(of: activity)
        return own == kind || reading(own) && reading(kind)
    }

    public static func holds(_ container: Container, _ activity: String) -> Bool {
        container.tabs[container.front].layout.holder(of: activity) != nil || container.pad.holder(of: activity) != nil
    }

    public static func desk(_ container: Container) -> [String] {
        var seen: Set<String> = []
        return (container.tabs[container.front].layout.activities + container.pad.activities).filter { seen.insert($0).inserted }
    }

    public static func drop(_ container: Container, activity: String, on part: PartID) -> Result<Container, ContainerNote> {
        let layout = container.active
        guard layout.root?.contains(part) == true else { return .success(container) }
        if let holder = layout.holder(of: activity) { return .failure(.alreadyInTab(holder.id)) }
        return .success(fill(container, activity: activity, in: part).0)
    }

    public static func openNvim(_ container: Container, root: String) -> (Container, ContainerNote?) {
        click(container, activity: ActivityID.nvim(root: root), kind: .nvim)
    }

    public static func terminalTarget(_ container: Container, root: String?, terminals: [String], new: Bool) -> (Container, TerminalMove) {
        guard root != nil else { return (container, .refused(.noWorktree)) }
        let layout = container.active
        guard !new else {
            guard layout.parts.count < partLimit else { return (container, .refused(.partLimit)) }
            let next = splitting(container, .down)
            return (next, .fill(next.active.keys ?? ""))
        }
        if let held = layout.keysPart, let activity = held.activity, terminals.contains(activity) {
            guard !container.padShown else {
                var next = container
                next.padShown = false
                return (next, .hidden)
            }
            return (closePart(container).0, .hidden)
        }
        let shown = layout.parts.first { $0.activity.map(terminals.contains) ?? false }?.activity
            ?? other(container).parts.first { $0.activity.map(terminals.contains) ?? false }?.activity
        if let shown, let next = bring(container, shown), let keys = next.active.keys { return (next, .shown(keys)) }
        switch target(container, kind: .terminal) {
        case .success(let (next, part)): return (next, .fill(part))
        case .failure(let note): return (container, .refused(note))
        }
    }

    public static func movePart(_ container: Container, _ id: PartID, to move: PartMove) -> (Container, ContainerNote?) {
        let source = container.active
        guard let root = source.root, let moved = root.part(id), let activity = moved.activity else { return (container, nil) }
        switch move {
        case .swap(let target):
            guard target != id, let other = root.part(target) else { return (container, nil) }
            var next = container
            var layout = source
            layout.zoom = source.zoom == nil ? nil : target
            layout.root = root.mapping { part in
                if part.id == id { return Part(id: id, activity: other.activity) }
                if part.id == target { return Part(id: target, activity: activity) }
                return part
            }
            next.active = layout
            return (take(next, target), nil)
        case .edge(let target, let side):
            guard target != id, root.contains(target), let rest = root.removing(id).node, let anchor = rest.part(target) else { return (container, nil) }
            let axis: Axis = side == .left || side == .right ? .right : .down
            let before = side == .left || side == .up
            var next = container
            var layout = source
            layout.zoom = nil
            layout.root = rest.replacing(target, with: .split(axis: axis, ratio: 0.5, first: .part(before ? moved : anchor), second: .part(before ? anchor : moved)))
            next.active = layout
            return (take(next, id), nil)
        case .tab(let index):
            return carry(container, moved, activity, to: index, pad: false)
        case .newTab:
            guard container.tabs.count < tabLimit else { return (container, .tabLimit) }
            var next = container
            next.tabs.append(next.makeTab())
            return carry(next, moved, activity, to: next.tabs.count - 1, pad: false)
        case .pad:
            return carry(container, moved, activity, to: container.front, pad: true)
        case .padOf(let index):
            return carry(container, moved, activity, to: index, pad: true)
        }
    }

    public static func dropZone(at point: CGPoint, in size: CGSize, on part: PartID) -> PartMove {
        let across = band(size.width)
        let down = band(size.height)
        let edges: [(CGFloat, CGFloat, Direction)] = [(point.x, across, .left), (size.width - point.x, across, .right), (point.y, down, .up), (size.height - point.y, down, .down)]
        guard let nearest = edges.filter({ $0.0 < $0.1 }).min(by: { $0.0 < $1.0 }) else { return .swap(part) }
        return .edge(part, nearest.2)
    }

    private static func band(_ extent: CGFloat) -> CGFloat {
        min(max(extent * 0.25, 48), 160)
    }

    private static func carry(_ container: Container, _ moved: Part, _ activity: String, to index: Int, pad: Bool) -> (Container, ContainerNote?) {
        guard container.tabs.indices.contains(index), index != container.front || pad != container.padShown else { return (container, nil) }
        let wanted = pad ? container.tabs[index].pad : container.tabs[index].layout
        if wanted.holder(of: activity) != nil { return (container, pad ? .alreadyOnPad : .alreadyInThatTab) }
        if index != container.front, (pad ? container.tabs[index].layout : container.tabs[index].pad).holder(of: activity) != nil { return (container, .alreadyInThatTab) }
        let empty = wanted.keysPart?.activity == nil ? wanted.keysPart : wanted.parts.first { $0.activity == nil }
        guard empty != nil || wanted.parts.count < partLimit else { return (container, pad ? .padFull : .tabFull) }
        var next = container
        var source = next.active
        if source.parts.count > 1, let current = source.root {
            let (rest, near) = current.removing(moved.id)
            source.root = rest
            source.used.removeAll { $0 == moved.id }
            if source.keys == moved.id { source.keys = near }
            if source.zoom == moved.id { source.zoom = nil }
        } else {
            source.root = .part(Part(id: moved.id))
        }
        next.active = source
        var dest = pad ? next.tabs[index].pad : next.tabs[index].layout
        let target: PartID
        if let empty {
            target = empty.id
            dest.root = dest.root?.mapping { $0.id == target ? Part(id: target, activity: activity) : $0 }
        } else {
            target = next.makePartID()
            let created = Node.part(Part(id: target, activity: activity))
            if let root = dest.root, let anchor = dest.keys ?? dest.parts.first?.id, let old = root.part(anchor) {
                dest.root = root.replacing(anchor, with: .split(axis: .right, ratio: 0.5, first: .part(old), second: created))
            } else {
                dest.root = created
            }
        }
        dest.zoom = nil
        if pad { next.tabs[index].pad = dest } else { next.tabs[index].layout = dest }
        next.front = index
        next.tabs[index].padShown = pad
        return (take(next, target), nil)
    }

    public static func newSessionTarget(_ container: Container) -> Result<(Container, PartID), ContainerNote> {
        let tab = container.tabs[container.front]
        guard tab.padShown || !tab.layout.activities.isEmpty, container.tabs.count < tabLimit else { return target(container, kind: .session) }
        let next = newTab(container).0
        return .success((next, next.active.keys ?? ""))
    }

    public static func showNew(_ container: Container, activity: String) -> (Container, ContainerNote?) {
        if let shown = bring(container, activity) { return (shown, nil) }
        switch newSessionTarget(container) {
        case .success(let (next, part)): return fill(next, activity: activity, in: part)
        case .failure(let note): return (container, note)
        }
    }

    public static func leftSessions(_ container: Container, closing index: Int) -> [String] {
        guard container.tabs.indices.contains(index) else { return [] }
        let closing = container.tabs[index]
        let kept = Set(container.tabs.indices.filter { $0 != index }.flatMap { container.tabs[$0].layout.activities + container.tabs[$0].pad.activities })
        var seen: Set<String> = []
        return (closing.layout.activities + closing.pad.activities)
            .compactMap { kept.contains($0) ? nil : ActivityID.sessionID(of: $0) }
            .filter { seen.insert($0).inserted }
    }

    public static func activityGone(_ container: Container, _ activity: String) -> (Container, ContainerNote?) {
        var next = container
        let empty = { (part: Part) in part.activity == activity ? Part(id: part.id) : part }
        for index in next.tabs.indices {
            next.tabs[index].layout.root = next.tabs[index].layout.root?.mapping(empty)
            next.tabs[index].pad.root = next.tabs[index].pad.root?.mapping(empty)
        }
        next.recent.removeAll { $0 == activity }
        if ActivityID.nvimRoot(of: activity) == next.lastNvim { next.lastNvim = nil }
        return (next, nil)
    }

    public static func successor(_ container: Container, old: String, new: String) -> (Container, ContainerNote?) {
        var next = container
        let from = ActivityID.session(old)
        let to = ActivityID.session(new)
        let swap = { (part: Part) in part.activity == from ? Part(id: part.id, activity: to) : part }
        for index in next.tabs.indices {
            next.tabs[index].layout.root = next.tabs[index].layout.root?.mapping(swap)
            next.tabs[index].pad.root = next.tabs[index].pad.root?.mapping(swap)
        }
        var seen: Set<String> = []
        next.recent = next.recent.map { $0 == from ? to : $0 }.filter { seen.insert($0).inserted }
        return (next, nil)
    }

    public static func noteKeys(_ container: Container, activity: String?) -> (Container, ContainerNote?) {
        (noting(container, activity), nil)
    }

    public static func views(of container: Container) -> (front: [String], behind: [String], keys: String?) {
        let front = container.active.activities
        let others = container.tabs.indices.flatMap { index in
            let tab = container.tabs[index]
            guard index == container.front else { return [tab.layout, tab.pad] }
            return [tab.padShown ? tab.layout : tab.pad]
        }
        var seen = Set(front)
        let behind = others.flatMap(\.activities).filter { seen.insert($0).inserted }
        return (front, behind, container.active.keysPart?.activity)
    }

    public static func suggestContext(_ container: Container) -> (keys: String?, activities: [String]) {
        let tab = container.tabs[container.front].layout
        let nearest = container.recent.first { tab.activities.contains($0) } ?? tab.activities.first
        guard let keys = tab.keysPart?.activity ?? nearest else { return (nil, container.padShown ? container.pad.activities : []) }
        var seen: Set<String> = []
        let own = container.padShown ? tab.activities + container.pad.activities : tab.activities
        return (keys, own.filter { seen.insert($0).inserted })
    }

    private static func endingZoom(_ container: Container) -> Container {
        var next = container
        var layout = next.active
        layout.zoom = nil
        next.active = layout
        return next
    }

    private static func noting(_ container: Container, _ activity: String?) -> Container {
        guard let activity else { return container }
        var next = container
        next.recent.removeAll { $0 == activity }
        next.recent.insert(activity, at: 0)
        if next.recent.count > Container.recentLimit { next.recent = Array(next.recent.prefix(Container.recentLimit)) }
        if let root = ActivityID.nvimRoot(of: activity) { next.lastNvim = root }
        return next
    }

    private static func take(_ container: Container, _ id: PartID) -> Container {
        var next = container
        var layout = next.active
        guard let part = layout.root?.part(id) else { return container }
        layout.keys = id
        layout.used.removeAll { $0 == id }
        layout.used.insert(id, at: 0)
        next.active = layout
        return noting(next, part.activity)
    }
}

extension Place {
    public init?(slot: String, in container: Container) {
        let base = slot.hasSuffix(".field") ? String(slot.dropLast(".field".count)) : slot
        if base.hasSuffix(".popup") { return nil }
        if base.hasSuffix(".sidebar") {
            self = .sidebar
            return
        }
        let layout = container.active
        if base.hasPrefix("part.") {
            let id = String(base.dropFirst("part.".count).prefix { $0 != "/" && $0 != "." })
            guard layout.root?.contains(id) == true else { return nil }
            self = .part(id)
            return
        }
        if let range = base.range(of: ".view/") {
            let activity = String(base[..<range.lowerBound]) + ":" + String(base[range.upperBound...])
            guard let holder = layout.holder(of: activity) else { return nil }
            self = .part(layout.keysPart?.activity == activity ? layout.keysPart!.id : holder.id)
            return
        }
        if base == AgentsSection.asideSlot || base.hasPrefix(AgentsSection.asideSlot + "."), let keys = layout.keys {
            self = .part(keys)
            return
        }
        return nil
    }
}

extension ShellScreenReport {
    public init(workspaceId: String, container: Container, place: Place, picked: String = "", bound: [String] = [], rootOf: (String) -> String? = { _ in nil }) {
        self.init(workspaceId: workspaceId)
        let (front, other, keysActivity) = ContainerRules.views(of: container)
        views = front
        viewsBehind = other
        viewsKeys = keysActivity
        var seen: Set<String> = []
        onScreen = (front.map(Self.item(of:)) + bound).filter { seen.insert($0).inserted }
        behind = other.map(Self.item(of:)).filter { seen.insert($0).inserted }
        if case .sidebar = place {
            keys = picked.isEmpty ? nil : ShellItem.sidebar(picked)
        } else {
            keys = keysActivity.map(Self.item(of:))
        }
        scratchRoot = keysActivity.flatMap { ActivityID.nvimRoot(of: $0) ?? (ActivityID.kind(of: $0) == .session ? rootOf($0) : nil) } ?? container.lastNvim
    }

    public static func item(of activity: String) -> String {
        switch ActivityID.kind(of: activity) {
        case .session: ShellItem.session(ActivityID.sessionID(of: activity) ?? "")
        case .nvim: "nvim:" + (ActivityID.nvimRoot(of: activity) ?? "")
        case .terminal: "terminal:" + (ActivityID.terminalID(of: activity) ?? "")
        case .page: ShellItem.page(ActivityID.plugin(of: activity))
        }
    }
}
