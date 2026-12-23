import Foundation
import Observation

struct FoldList {
    static let limit = 200

    private(set) var keys: [String]
    private let key: String
    private let defaults: UserDefaults?

    init(key: String, defaults: UserDefaults?) {
        self.key = key
        self.defaults = defaults
        keys = defaults?.stringArray(forKey: key) ?? []
    }

    static func forget(prefix: String, in defaults: UserDefaults?) {
        guard let defaults else { return }
        for key in defaults.dictionaryRepresentation().keys where key.hasPrefix(prefix) { defaults.removeObject(forKey: key) }
    }

    func contains(_ fold: String) -> Bool {
        keys.contains(fold)
    }

    mutating func set(_ on: Bool, for fold: String) {
        guard on != contains(fold) else { return }
        keys.removeAll { $0 == fold }
        if on { keys.append(fold) }
        keys = Array(keys.suffix(Self.limit))
        defaults?.set(keys, forKey: key)
    }
}

@MainActor
@Observable
public final class QuestionFolds {
    public static let defaultsKey = "questionFolds"

    private var folded: FoldList

    public init(defaults: UserDefaults?) {
        folded = FoldList(key: Self.defaultsKey, defaults: defaults)
    }

    public static func key(session: String, elicitation: String) -> String {
        session + "/" + elicitation
    }

    public func isFolded(_ key: String) -> Bool {
        folded.contains(key)
    }

    public func set(_ fold: Bool, for key: String) {
        folded.set(fold, for: key)
    }
}

extension Elicitation {
    public func foldSummary(_ draft: ElicitationDraft, agentName: String) -> (title: String, detail: String) {
        let asking = agentName + (isURL ? " needs you to sign in" : " is asking")
        let all = questions
        guard !isURL, !all.isEmpty else { return (asking, request.message.isEmpty ? request.url ?? "" : request.message) }
        let page = min(draft.page, all.count - 1)
        let current = all[page].field
        let heading = current.description.isEmpty || current.type == "text" ? current.label : current.description
        guard all.count > 1 else { return (asking, heading) }
        return (asking + " · \(page + 1) of \(all.count)", heading)
    }
}
