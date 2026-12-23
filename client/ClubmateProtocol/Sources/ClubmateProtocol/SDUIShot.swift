public struct SDUIShot: Sendable, Hashable {
    public enum Side: String, Sendable {
        case before
        case after
    }

    public struct Picture: Sendable, Hashable {
        public let label: String
        public let side: Side?
        public let image: ImageRef
        public let other: Int?

        public var name: String {
            [label, side?.rawValue ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
        }
    }

    public let label: String
    public let before: ImageRef?
    public let after: ImageRef

    public init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let after = fields["after"].flatMap(ImageRef.init) else { return nil }
        label = fields["label"]?.stringValue ?? ""
        before = fields["before"].flatMap(ImageRef.init)
        self.after = after
    }

    public static func pictures(_ shots: [SDUIShot]) -> [Picture] {
        var pictures: [Picture] = []
        for shot in shots {
            let index = pictures.count
            if let before = shot.before {
                pictures.append(Picture(label: shot.label, side: .before, image: before, other: index + 1))
                pictures.append(Picture(label: shot.label, side: .after, image: shot.after, other: index))
            } else {
                pictures.append(Picture(label: shot.label, side: nil, image: shot.after, other: nil))
            }
        }
        return pictures
    }
}
