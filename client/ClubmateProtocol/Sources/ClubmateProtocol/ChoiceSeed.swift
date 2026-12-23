public struct ChoiceSeed: Equatable, Sendable {
    public var picks: [String]
    public var other: String?

    public init(picks: [String], other: String?) {
        self.picks = picks
        self.other = other
    }

    public init(_ choice: SDUINode) {
        picks = choice.choiceOptions().filter(\.on).map(\.value)
        other = choice.choiceOther().flatMap { $0.on ? $0.value ?? "" : nil }
    }

    public static func resolve(draft: ChoiceSeed?, server: ChoiceSeed, seen: ChoiceSeed?) -> ChoiceSeed {
        guard let draft, seen == nil || seen == server else { return server }
        return draft
    }
}
