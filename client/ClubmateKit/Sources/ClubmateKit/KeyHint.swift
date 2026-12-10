public enum KeyHint {
    public static func dock(control: Bool, command: Bool, option: Bool, shift: Bool) -> Bool {
        command && !control && !option && !shift
    }
}
