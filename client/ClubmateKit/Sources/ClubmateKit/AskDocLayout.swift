public enum AskDocKeys {
    public static func host(keyCode: UInt16, command: Bool, control: Bool, option: Bool, shift: Bool) -> Bool {
        guard command || control || option else { return false }
        let pageKey = keyCode == 36 || keyCode == 76 || keyCode == 42
        return !(pageKey && command && !control && !option && !shift)
    }
}
