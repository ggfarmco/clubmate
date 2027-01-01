import Foundation

public enum PopupKey: Equatable, Sendable {
    case close
    case switchFocus
    case zoomIn
    case zoomOut
    case zoomReset
    case find
    case findNext
    case findPrevious
    case closeFind
    /// The page of the document leaves a field or folds a card.
    case leave
}

public enum PopupKeys {
    public static let escape: UInt16 = 53
    public static let returnKey: UInt16 = 36

    public static func key(keyCode: UInt16, characters: String?, command: Bool, control: Bool, option: Bool, shift: Bool, document: Bool, lightbox: Bool, finding: Bool = false, leaving: Bool = false) -> PopupKey? {
        if keyCode == escape, !command, !control, !option, !shift {
            return lightbox ? nil : finding ? .closeFind : leaving ? .leave : .close
        }
        if keyCode == returnKey, shift, finding, !command, !control, !option {
            return .findPrevious
        }
        guard command, !control, !option, let characters = characters?.lowercased() else { return nil }
        switch (characters, shift) {
        case ("w", false): return .close
        case ("j", true): return .switchFocus
        case ("=", false), ("+", _): return document ? .zoomIn : nil
        case ("-", false): return document ? .zoomOut : nil
        case ("0", false): return document ? .zoomReset : nil
        case ("f", false): return document ? .find : nil
        case ("g", false): return document && finding ? .findNext : nil
        case ("g", true): return document && finding ? .findPrevious : nil
        default: return nil
        }
    }

    public static func pageFindKey(keyCode: UInt16, characters: String?, command: Bool, control: Bool, option: Bool, shift: Bool, finding: Bool) -> PopupKey? {
        switch key(keyCode: keyCode, characters: characters, command: command, control: control, option: option, shift: shift, document: true, lightbox: false, finding: finding) {
        case .find: .find
        case .findNext: .findNext
        case .findPrevious: .findPrevious
        case .closeFind: .closeFind
        default: nil
        }
    }

    public static func browserKey(keyCode: UInt16, characters: String?, command: Bool, control: Bool, option: Bool, shift: Bool, finding: Bool, inPage: Bool) -> PopupKey? {
        switch pageFindKey(keyCode: keyCode, characters: characters, command: command, control: control, option: option, shift: shift, finding: finding) {
        case .find: return .find
        case .findNext: return .findNext
        case .findPrevious where command || !inPage: return .findPrevious
        case .closeFind where !inPage: return .closeFind
        default: break
        }
        guard [returnKey, 76].contains(keyCode), !command, !control, !option, !shift, !inPage, !finding else { return nil }
        return .close
    }
}
