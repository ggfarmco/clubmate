import Foundation
import Observation

@MainActor
@Observable
public final class QuestionFolds {
    public static let defaultsKey = "questionFolds"
    public static let limit = 200

    @ObservationIgnored private let defaults: UserDefaults?
    private var folded: [String] = []

    public init(defaults: UserDefaults?) {
        self.defaults = defaults
        folded = defaults?.stringArray(forKey: Self.defaultsKey) ?? []
    }

    public static func key(session: String, elicitation: String) -> String {
        session + "/" + elicitation
    }

    public func isFolded(_ key: String) -> Bool {
        folded.contains(key)
    }

    public func set(_ fold: Bool, for key: String) {
        guard fold != isFolded(key) else { return }
        folded.removeAll { $0 == key }
        if fold { folded.append(key) }
        folded = Array(folded.suffix(Self.limit))
        defaults?.set(folded, forKey: Self.defaultsKey)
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
