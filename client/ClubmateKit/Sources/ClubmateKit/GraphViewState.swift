import CoreGraphics
import Foundation

public struct GraphViewState: Sendable, Equatable {
    public static let zoomRange: ClosedRange<CGFloat> = 0.5...2
    public static let fitFloor: CGFloat = 0.8
    public static let step: CGFloat = 1.25

    private var zooms: [String: CGFloat] = [:]
    private var open: [String: Bool] = [:]
    private var picks: [GraphKey: Pick] = [:]
    private var steps: [GraphKey: [String]] = [:]

    private struct Pick: Sendable, Equatable {
        var step: String
        var move: Int?
        var kept = false
    }

    public init() {}

    public static func fit(width: CGFloat, content: CGFloat) -> CGFloat {
        guard width > 0, content > 0 else { return 1 }
        return max(fitFloor, min(1, width / content))
    }

    public static func clamp(_ zoom: CGFloat) -> CGFloat {
        min(zoomRange.upperBound, max(zoomRange.lowerBound, zoom))
    }

    public static func reveal(_ card: CGRect, of content: CGSize, in pane: CGSize, at offset: CGPoint, margin: CGFloat) -> CGPoint? {
        let axis = { (low: CGFloat, high: CGFloat, content: CGFloat, pane: CGFloat, at: CGFloat) -> CGFloat in
            guard content > pane else { return at }
            let start = low - margin < at ? low - margin : max(at, high + margin - pane)
            return min(max(0, min(start, low)), content - pane)
        }
        let point = CGPoint(
            x: axis(card.minX, card.maxX, content.width, pane.width, offset.x),
            y: axis(card.minY, card.maxY, content.height, pane.height, offset.y)
        )
        return point == offset ? nil : point
    }

    public func zoom(_ id: String) -> CGFloat? {
        zooms[id]
    }

    public mutating func zoom(_ id: String, steps: Int, from current: CGFloat) {
        zooms[id] = Self.clamp(current * pow(Self.step, CGFloat(steps)))
    }

    public mutating func setZoom(_ id: String, _ zoom: CGFloat) {
        zooms[id] = Self.clamp(zoom)
    }

    public mutating func fit(_ id: String) {
        zooms[id] = nil
    }

    public func historyOpen(_ id: String, default initial: Bool = false) -> Bool {
        open[id] ?? initial
    }

    public mutating func toggleHistory(_ id: String, default initial: Bool = false) {
        open[id] = !historyOpen(id, default: initial)
    }

    public mutating func present(_ key: GraphKey, _ steps: [String]) {
        self.steps[key] = steps
        if steps.isEmpty { picks[key]?.kept = false }
    }

    public func picked(_ key: GraphKey) -> String? {
        picks[key].flatMap { steps[key]?.contains($0.step) == true ? $0.step : nil }
    }

    public func move(_ key: GraphKey) -> Int? { picked(key) == nil ? nil : picks[key]?.move }

    public mutating func pick(_ key: GraphKey, _ step: String?) {
        picks[key] = step.map { Pick(step: $0) }
    }

    public mutating func setMove(_ key: GraphKey, _ index: Int?) {
        picks[key]?.move = index
        picks[key]?.kept = false
    }

    public mutating func escape(_ key: GraphKey) -> Bool {
        guard picked(key) != nil else { return false }
        if picks[key]?.move != nil { setMove(key, nil) } else { picks[key] = nil }
        return true
    }

    public mutating func keep(_ key: GraphKey) { picks[key]?.kept = true }

    public mutating func shown(slot: String, in workspace: String) {
        for key in picks.keys where key.slot == slot && key.workspace == workspace { picks[key]?.kept = false }
    }

    public mutating func left(slot: String, for next: String, in workspace: String) {
        picks = picks.filter { key, pick in key.workspace != workspace || (key.slot == slot ? pick.kept : key.slot == next || !pick.kept) }
    }
}

public struct GraphKey: Hashable, Sendable {
    public let workspace: String
    public let slot: String
    public let node: String

    public init(workspace: String, slot: String, node: String?) {
        self.workspace = workspace
        self.slot = slot
        self.node = node ?? ""
    }
}
