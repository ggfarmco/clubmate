import Foundation

public struct FooterFit: Equatable, Sendable {
    public struct Widths: Equatable, Sendable {
        public var space: Double
        public var fixed: Double
        public var label: Double
        public var message: Double
        public var name: Double
        public var usage: Double
        public var shortUsage: Double
        public var tail: Double
        public var shortTail: Double

        public init(space: Double, fixed: Double = 0, label: Double = 0, message: Double = 0, name: Double = 0, usage: Double = 0, shortUsage: Double = 0, tail: Double = 0, shortTail: Double = 0) {
            self.space = space
            self.fixed = fixed
            self.label = label
            self.message = message
            self.name = name
            self.usage = usage
            self.shortUsage = shortUsage
            self.tail = tail
            self.shortTail = shortTail
        }
    }

    public static let gap: Double = 14
    public static let reserve: Double = 320
    public static let longestName: Double = 320
    public static let shortestName: Double = 96

    public let label: Bool
    /// The words of the usage. The button itself never goes away.
    public let usage: Bool
    public let name: Double?
    public let message: Double
    public let short: Bool

    public init(_ widths: Widths) {
        let taken = { (width: Double) in width > 0 ? width + Self.gap : 0 }
        let name = min(widths.name, Self.longestName)
        let least = min(name, Self.shortestName)
        let more = widths.usage > 0 ? widths.usage - widths.shortUsage : 0
        let whole = widths.space - widths.fixed - taken(widths.message) - taken(widths.shortUsage)
        short = widths.tail > 0 && taken(widths.tail) > whole
        let tail = taken(short ? widths.shortTail : widths.tail)
        let left = short ? 0 : whole - tail
        let steps = [(true, true, true), (false, true, true), (false, false, true)]
        let step = steps.first { label, usage, _ in
            (label ? taken(widths.label) : 0) + (usage ? more : 0) + taken(least) <= left
        } ?? (false, false, false)
        label = step.0 && widths.label > 0
        usage = step.1 && widths.usage > 0
        let rest = left - (label ? taken(widths.label) : 0) - (usage ? more : 0)
        self.name = step.2 && name > 0 ? min(name, rest - Self.gap) : nil
        message = max(0, min(widths.message, widths.space - widths.fixed - taken(widths.shortUsage) - tail - Self.gap))
    }

    public static func dock(footer: Double) -> Double {
        max(DockModel.fewestWidth, footer - reserve)
    }
}
