public enum KeyHint: Equatable, Sendable {
    case tabs
    case dock

    public static func held(control: Bool, command: Bool, option: Bool, shift: Bool) -> KeyHint? {
        guard command, !control, !shift else { return nil }
        return option ? .dock : .tabs
    }
}
