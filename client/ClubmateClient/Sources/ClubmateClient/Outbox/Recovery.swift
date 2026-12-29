import Foundation
import ClubmateProtocol

public struct RecoveryEntry: Codable, Sendable, Equatable {
    public let workspace: WorkspaceRef
    public let text: String
}

extension QueuedAction {
    var recoverableText: String? {
        typed ?? act.value?["text"]?.stringValue ?? act.value?.stringValue
    }
}

private struct RecoveredText {
    var entries: [RecoveryEntry] = []

    mutating func keep(_ draft: ActionDraft) {
        if let text = draft.value.stringValue { return keep(draft.ref.workspace, text) }
        let fields = LocalState(draft: draft.value).fields
        for (key, value) in fields.sorted(by: { $0.key < $1.key }) {
            guard let text = value.stringValue else { continue }
            if let split = key.range(of: DocumentEdit.separator),
               let edit = DocumentEdit(String(key[..<split.lowerBound]), text), edit.key == key {
                keep(draft.ref.workspace, edit.text)
            } else {
                keep(draft.ref.workspace, text)
            }
        }
    }

    mutating func keep(_ workspace: WorkspaceRef, _ text: String?) {
        guard let text, !text.isEmpty else { return }
        entries.append(.init(workspace: workspace, text: text))
    }

    mutating func append(_ unsent: Unsent) {
        for draft in unsent.drafts { keep(draft) }
        for item in unsent.actions {
            if let text = item.recoverableText {
                keep(.init(computer: item.computer, workspace: item.act.workspace), text)
            } else if let draft = item.draft {
                keep(draft)
            }
        }
    }
}

extension Outbox {
    public func recovery(for retired: LocalReferences) async throws -> [RecoveryEntry] {
        var result = RecoveredText()
        var seen = Set<String>()
        for id in retired.retired where !id.isEmpty && seen.insert(id).inserted {
            result.append(try await storage.retiredUnsent(of: id))
        }
        return result.entries
    }
}
