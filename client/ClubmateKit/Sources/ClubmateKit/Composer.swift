import Foundation
import Observation
import ClubmateProtocol

public struct ComposerCommand: Sendable, Equatable, Identifiable {
    public let name: String
    public let description: String
    public let hint: String

    public var id: String { name }

    public init(name: String, description: String, hint: String) {
        self.name = name
        self.description = description
        self.hint = hint
    }

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let name = fields["name"]?.stringValue, !name.isEmpty else { return nil }
        self.init(name: name, description: fields["description"]?.stringValue ?? "", hint: fields["hint"]?.stringValue ?? "")
    }
}

public enum ComposerKey: Sendable, Equatable {
    case send
    case escape
    case up
    case down
    case enter
    case accept
    case attach

    public init?(keyCode: UInt16, characters: String?, command: Bool, control: Bool, option: Bool, shift: Bool) {
        let returnKey = keyCode == 36 || keyCode == 76
        if returnKey, command, !control, !option, !shift {
            self = .send
            return
        }
        if characters == "@", !command, !control {
            self = .attach
            return
        }
        if control, !command, !option, !shift {
            switch keyCode {
            case 38, 45: self = .down
            case 40, 35: self = .up
            default: return nil
            }
            return
        }
        guard !command, !control, !option, !shift else { return nil }
        switch keyCode {
        case 36, 76: self = .enter
        case 48: self = .accept
        case 53: self = .escape
        case 126: self = .up
        case 125: self = .down
        default: return nil
        }
    }
}

public enum ComposerEffect: Sendable, Equatable {
    case send(String)
    case continueStep
    case stop
    case attachFile
    case handled
}

@MainActor
@Observable
public final class ComposerModel {
    public var text = "" {
        didSet {
            guard text != oldValue else { return }
            if !pasted.isEmpty { follow(from: oldValue) }
            highlighted = 0
            if text != dismissed { dismissed = nil }
            if text.isEmpty != oldValue.isEmpty { onTyping?() }
        }
    }
    @ObservationIgnored public var onTyping: (() -> Void)?
    public var uploads = 0
    /// The user closed the form of this text. An upload that ends later writes nothing.
    public fileprivate(set) var isDiscarded = false
    public var files: [JSONValue] = []
    public var chips: [SDUIAttachment] { files.compactMap(SDUIAttachment.init) }

    public func attach(_ value: JSONValue, save: (JSONValue) -> Void) {
        guard var fields = value.objectValue else { return }
        fields["id"] = .string(UUID().uuidString)
        if fields["path"] == nil { fields["path"] = fields["name"] }
        files.append(.object(fields))
        save(.array(files))
    }

    public var submittedFiles: [JSONValue] {
        files.compactMap { file in
            guard var fields = file.objectValue else { return nil }
            fields["id"] = nil
            if fields["ref"] != nil { fields["path"] = nil }
            return .object(fields)
        }
    }

    public var commands: [ComposerCommand] = []
    public var running = false
    public var stepsOut = false
    public var continues = false
    public var prompt: String?
    public var caret: Int?
    public private(set) var highlighted = 0
    public private(set) var draftRev = 0
    public private(set) var submitRequest = 0
    private var dismissed: String?
    @ObservationIgnored private var pasted: [UUID: Range<Int>] = [:]

    public init() {}

    @discardableResult
    public func apply(draft: String, rev: Int) -> Bool {
        guard rev > draftRev else { return false }
        draftRev = rev
        text = draft
        caret = draft.count
        return true
    }

    public var suggestions: [ComposerCommand] {
        guard text.hasPrefix("/"), text != dismissed else { return [] }
        let typed = text.dropFirst()
        guard !typed.contains(where: \.isWhitespace) else { return [] }
        return commands.filter { $0.name.lowercased().hasPrefix(typed.lowercased()) }
    }

    public func handle(_ key: ComposerKey, before: Character? = nil) -> ComposerEffect? {
        switch key {
        case .send:
            let prompt = text.trimmingCharacters(in: .whitespacesAndNewlines)
            if prompt.isEmpty { return continues ? .continueStep : .handled }
            return .send(prompt)
        case .enter:
            guard suggestions.isEmpty else { return handle(.accept) }
            let prompt = text.trimmingCharacters(in: .whitespacesAndNewlines)
            return prompt.isEmpty ? .handled : .send(prompt)
        case .escape:
            if !suggestions.isEmpty {
                dismissed = text
                return .handled
            }
            return running && !stepsOut ? .stop : nil
        case .up, .down:
            let count = suggestions.count
            guard count > 0 else { return nil }
            highlighted = (highlighted + (key == .down ? 1 : -1) + count) % count
            return .handled
        case .accept:
            let shown = suggestions
            if shown.isEmpty, text.isEmpty, let prompt, !prompt.isEmpty {
                text = prompt
                caret = prompt.count
                return .handled
            }
            guard shown.indices.contains(highlighted) else { return nil }
            choose(shown[highlighted])
            return .handled
        case .attach:
            guard before.map(\.isWhitespace) ?? true else { return nil }
            return .attachFile
        }
    }

    public func character(before caret: String.Index?) -> Character? {
        guard let caret else { return text.last }
        guard caret > text.startIndex, caret <= text.endIndex else { return nil }
        return text[text.index(before: caret)]
    }

    public func choose(_ command: ComposerCommand) {
        text = "/\(command.name) "
    }

    public func requestSubmit() {
        submitRequest += 1
    }

    /// An image path in the text. It stays there until its attachment is saved.
    public struct PastedImage: Sendable {
        public let id = UUID()
        public let path: String
    }

    public func pastedImages(after old: String, isFile: (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }) -> [PastedImage] {
        let now = Array(text), before = Array(old)
        var head = 0
        while head < min(now.count, before.count), now[head] == before[head] { head += 1 }
        var tail = 0
        while tail < min(now.count, before.count) - head, now[now.count - 1 - tail] == before[before.count - 1 - tail] { tail += 1 }
        guard now.count - tail - head > 1, let found = Self.imagePaths(in: Array(now[head..<(now.count - tail)]), isFile: isFile) else { return [] }
        return found.map { path, range in
            let image = PastedImage(path: path)
            pasted[image.id] = range.lowerBound + head..<range.upperBound + head
            return image
        }
    }

    /// Takes the path out of the text and gives the new place of an old position. Nil when the user changed or deleted the path.
    public func removePasted(_ id: UUID) -> ((Int) -> Int)? {
        guard let range = pasted.removeValue(forKey: id) else { return nil }
        var now = Array(text)
        now.removeSubrange(range)
        text = String(now)
        return { $0 >= range.upperBound ? $0 - range.count : min($0, range.lowerBound) }
    }

    public func forgetPasted(_ id: UUID) { pasted[id] = nil }

    /// An edit before or after a path moves it. An edit inside makes it text of the user.
    private func follow(from old: String) {
        let now = Array(text), before = Array(old)
        let head = zip(now, before).prefix { $0 == $1 }.count
        let tail = zip(now.reversed(), before.reversed()).prefix { $0 == $1 }.count
        let shift = now.count - before.count
        pasted = pasted.compactMapValues { range in
            if range.upperBound <= head { return range }
            guard before.count - range.lowerBound <= tail else { return nil }
            return range.lowerBound + shift..<range.upperBound + shift
        }
    }

    private static let imageExtensions: Set<String> = ["png", "jpg", "jpeg", "gif", "webp"]

    /// The paths with their places. The places together cover all that was inserted, so no empty line stays.
    private static func imagePaths(in inserted: [Character], isFile: (String) -> Bool) -> [(String, Range<Int>)]? {
        if let path = imagePath(String(inserted).trimmingCharacters(in: .whitespacesAndNewlines), isFile: isFile) { return [(path, inserted.indices)] }
        var found: [(String, Range<Int>)] = []
        for line in inserted.split(whereSeparator: \.isNewline) {
            let candidate = String(line).trimmingCharacters(in: .whitespaces)
            if candidate.isEmpty { continue }
            guard let path = imagePath(candidate, isFile: isFile) else { return nil }
            let start = found.isEmpty ? 0 : line.startIndex
            if let last = found.indices.last { found[last].1 = found[last].1.lowerBound..<start }
            found.append((path, start..<inserted.count))
        }
        return found.count > 1 ? found : nil
    }

    private static func imagePath(_ candidate: String, isFile: (String) -> Bool) -> String? {
        var path = candidate
        if path.count > 1, let quote = path.first, quote == "'" || quote == "\"", path.last == quote {
            path = String(path.dropFirst().dropLast())
        }
        if path.hasPrefix("file://") {
            guard let url = URL(string: path), url.isFileURL else { return nil }
            path = url.path
        } else if path.hasPrefix("~/") {
            path = NSString(string: path).expandingTildeInPath
        }
        guard path.hasPrefix("/"), imageExtensions.contains((path as NSString).pathExtension.lowercased()) else { return nil }
        if isFile(path) { return path }
        let unescaped = path.replacing(/\\(.)/) { String($0.1) }
        return unescaped != path && isFile(unescaped) ? unescaped : nil
    }
}

@MainActor
@Observable
public final class FormTyping {
    public private(set) var form: String?

    public func focus(_ form: String, _ on: Bool) {
        if on { self.form = form } else if self.form == form { self.form = nil }
    }

    public func elsewhere(than key: String?) -> Bool {
        guard let form, let key, form != key else { return false }
        return form.prefix { $0 != "|" } == key.prefix { $0 != "|" }
    }
}

@MainActor
public final class ComposerDrafts {
    private var models: [String: ComposerModel] = [:]
    private struct LeftForm {
        weak var form: FormState?
    }

    private var forms: [String: FormState] = [:]
    private var leftForms: [String: LeftForm] = [:]
    private var connectCards: [String: ConnectCardModel] = [:]
    public private(set) var focused: String?
    public var typingChanged: (() -> Void)?

    public init() {}

    public func typing(session: String) -> Bool {
        models.contains { Self.session(of: $0.key) == session && !$0.value.text.isEmpty }
    }

    public static func session(of id: String) -> String {
        String(id.prefix { $0 != "/" })
    }

    public func focus(_ id: String, _ on: Bool) {
        if on {
            focused = id
        } else if focused == id {
            focused = nil
        }
    }

    public let formTyping = FormTyping()

    public private(set) var confirming: Set<String> = []

    public func confirm(session: String, _ open: Bool) {
        if open { confirming.insert(session) } else { confirming.remove(session) }
    }

    public func focusedEmpty(session: String) -> Bool {
        guard let focused, Self.session(of: focused) == session else { return false }
        return models[focused]?.text.isEmpty ?? false
    }

    public func model(for id: String) -> ComposerModel {
        if let model = models[id] { return model }
        let model = ComposerModel()
        model.onTyping = { [weak self] in self?.typingChanged?() }
        models[id] = model
        return model
    }

    public func discard() {
        models.values.forEach { $0.isDiscarded = true }
    }

    public func connectCard(for id: String) -> ConnectCardModel {
        if let model = connectCards[id] { return model }
        let model = ConnectCardModel()
        connectCards[id] = model
        return model
    }

    public func type(_ text: String, session: String) -> Bool {
        guard let id = echoes.composer(of: session) else { return false }
        let model = model(for: id)
        model.text.append(text)
        model.caret = model.text.count
        return true
    }

    func seed(_ text: String, session: String) {
        let id = "\(session)/0"
        shown(id)
        model(for: id).text = text
    }

    func take(session: String) -> String {
        guard let model = echoes.composer(of: session).flatMap({ models[$0] }) else { return "" }
        defer { model.text = "" }
        return model.text
    }

    public func form(for id: String) -> FormState {
        if let form = forms[id] { return form }
        let form = leftForms.removeValue(forKey: id)?.form ?? FormState()
        form.key = id
        forms[id] = form
        return form
    }

    public func left(form id: String) {
        guard let form = forms[id], !form.unsent, !form.mounted else { return }
        leftForms = leftForms.filter { $0.value.form != nil }
        leftForms[id] = LeftForm(form: form)
        forms[id] = nil
    }

    public let echoes = ComposerEchoes()

    public func send(_ id: String, text: String) -> String {
        if let model = models[id], model.text.trimmingCharacters(in: .whitespacesAndNewlines) == text { model.text = "" }
        return echoes.sent(text, composer: id)
    }

    public func failed(_ echo: String, text: String, composer id: String) {
        echoes.failed(echo, composer: id)
        let model = model(for: echoes.composer(of: Self.session(of: id)) ?? id)
        model.text = model.text.isEmpty ? text : text + "\n\n" + model.text
    }

    public func shown(_ id: String) {
        let old = echoes.composer(of: Self.session(of: id))
        echoes.shown(composer: id)
        guard let old, old != id, let left = models[old], !left.text.isEmpty else { return }
        let model = model(for: id)
        if model.text.isEmpty { model.text = left.text }
        left.text = ""
    }
}

@MainActor
@Observable
public final class ComposerEchoes {
    public struct Echo: Identifiable, Equatable, Sendable {
        public let id: String
        public let text: String
        fileprivate let base: Int
        fileprivate var gen: Int
    }

    private var sessions: [String: [Echo]] = [:]
    private var composers: [String: String] = [:]
    private var counter = 0

    public init() {}

    public func echoes(session: String) -> [Echo] {
        sessions[session] ?? []
    }

    func composer(of session: String) -> String? {
        composers[session]
    }

    func sent(_ text: String, composer: String) -> String {
        let session = ComposerDrafts.session(of: composer)
        let list = sessions[session] ?? []
        let base = Self.gen(of: composer)
        counter += 1
        let echo = Echo(id: "\(session)/echo/\(counter)", text: text, base: base, gen: max(base, list.last?.gen ?? base) + 1)
        sessions[session] = list + [echo]
        return echo.id
    }

    func failed(_ id: String, composer: String) {
        let session = ComposerDrafts.session(of: composer)
        guard var list = sessions[session], let i = list.firstIndex(where: { $0.id == id }) else { return }
        list.remove(at: i)
        for j in list.indices where j >= i { list[j].gen -= 1 }
        sessions[session] = list.isEmpty ? nil : list
    }

    func shown(composer: String) {
        let session = ComposerDrafts.session(of: composer)
        composers[session] = composer
        guard let list = sessions[session] else { return }
        let gen = Self.gen(of: composer)
        let kept = list.filter { gen < $0.gen && gen >= $0.base }
        sessions[session] = kept.isEmpty ? nil : kept
    }

    private static func gen(of composer: String) -> Int {
        composer.split(separator: "/").last.flatMap { Int($0) } ?? 0
    }
}
