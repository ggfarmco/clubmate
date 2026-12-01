import Foundation

public enum AskDocAside {
    public static let stackedBelow: Double = 990
    public static let wideFrom: Double = 1430
    public static let narrow: Double = 400
    public static let wide: Double = 440
    public static let docMin: Double = 590
    public static let asideMin: Double = 320

    public static func stacked(main: Double) -> Bool {
        main > 0 && main < stackedBelow
    }

    public static func limit(main: Double) -> Double {
        max(asideMin, main - docMin)
    }

    public static func width(main: Double, dragged: Double?) -> Double {
        let preferred = dragged ?? (main >= wideFrom ? wide : narrow)
        return min(max(preferred, asideMin), limit(main: main))
    }
}

public enum AskDocKeys {
    public static func host(keyCode: UInt16, command: Bool, control: Bool, option: Bool, shift: Bool) -> Bool {
        guard command || control || option else { return false }
        let pageKey = keyCode == 36 || keyCode == 76 || keyCode == 42
        return !(pageKey && command && !control && !option && !shift)
    }
}
