import SwiftUI

import ClubmateClient
import ClubmateKit
import ClubmateProtocol

/// What the person keeps for themselves about the document in the window: the notes that are not sent, and if they read this version. The
/// computer says who gets the notes, and the page says what changed.
@MainActor
@Observable
final class DocumentNotes {
    struct Facts: Decodable, Equatable {
        struct Item: Codable, Equatable { let id, digest: String }
        struct Refusal: Decodable, Equatable {}
        struct Batch: Decodable, Equatable {
            let id: String
            let count: Int
            let items: [String]?
            let acts: [String]?
        }

        let count: Int
        let items: [Item]?
        let session: String?
        let refusal: Refusal?
        let batch: Batch?
    }

    /// What the page says: `batch` of the notes on their way, `send` and `scope` of the ones that wait, so the list and the card have the same words.
    struct Kept: Decodable, Equatable {
        let isRead: Bool
        let batch, send, scope: String
    }

    enum Key: String { case cancel = "notes.cancel", session = "notes.session", send = "notes.send", reviewed = "notes.reviewed" }

    private(set) var facts: Facts?
    var kept: Kept?
    /// Why the last press of the list did nothing.
    var problem: String?
    /// A press is on its way, so a second one does nothing.
    private(set) var isBusy = false
    /// A thread with a note of the batch leads to the session that has it.
    private var thread: String?

    func show(_ value: JSONValue?, threads: [String: [String: JSONValue]]) {
        let new = try? value?.decode(Facts.self)
        if facts != new { facts = new }
        let sent = Set(new?.batch?.items ?? [])
        let found = threads.first { $0.value["messages"]?.arrayValue?.contains { sent.contains($0["id"]?.stringValue ?? "") } == true }?.key
        if thread != found { thread = found }
    }

    func leave() { (facts, kept, problem, isBusy, thread) = (nil, nil, nil, false, nil) }

    func marked(_ words: String?) { (problem, isBusy) = (words, false) }

    fileprivate var canSend: Bool { facts.map { $0.count > 0 && $0.refusal == nil } ?? false }

    /// What the arrows reach, in the order of the screen.
    var keys: [Key] {
        let acts = facts?.batch?.acts ?? []
        return [
            acts.contains("cancel") ? .cancel : nil, acts.contains("openSession") && thread != nil ? .session : nil,
            canSend ? .send : nil, kept?.isRead == false ? .reviewed : nil,
        ].compactMap(\.self)
    }

    func press(_ key: Key, in threads: DocumentThreads) {
        guard !isBusy, keys.contains(key) else { return }
        (problem, isBusy) = (nil, true)
        // A refusal comes with its words by `marked`.
        let done: (JSONValue?) -> Void = { [weak self] _ in self?.isBusy = false }
        switch key {
        case .reviewed: threads.markReviewed()
        case .cancel: threads.press("cancelEdit", ["edit": .string(facts?.batch?.id ?? "")], done: done)
        case .session:
            threads.isListed = false
            threads.press("openSession", ["thread": .string(thread ?? "")], done: done)
        case .send:
            // What the person sees now. The computer refuses when a note or the recipient is another one.
            let items = (facts?.items ?? []).map { JSONValue.object(["id": .string($0.id), "digest": .string($0.digest)]) }
            threads.press("sendNotes", ["batch": .string(ReviewRecord.id("b")), "notes": .array(items), "session": .string(facts?.session ?? "")], done: done)
        }
    }
}

/// The end of the list of threads: Send N notes with the recipient under it, and Mark reviewed.
struct DocumentNotesFoot: View {
    let notes: DocumentNotes
    let current: String
    let press: (String) -> Void

    @State private var hovered: DocumentNotes.Key?
    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Rectangle().fill(theme.border).frame(height: 1).padding(.vertical, theme.spacing.s)
            if let batch = notes.facts?.batch, let words = notes.kept?.batch, !words.isEmpty {
                HStack(spacing: theme.spacing.s) {
                    Text("\(batch.count) note\(batch.count == 1 ? "" : "s") · \(words)")
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.leading, theme.spacing.l)
                        .testNode("notes.batch", role: "text", label: words)
                    Spacer(minLength: 0)
                    button(.cancel, "Cancel")
                    button(.session, "Open session")
                }
            }
            HStack(spacing: theme.spacing.s) {
                if let send = notes.kept?.send, !send.isEmpty { button(.send, send, isShown: true) }
                Spacer(minLength: 0)
                if notes.kept?.isRead == true {
                    Label("Reviewed", systemImage: "checkmark")
                        .padding(.horizontal, theme.spacing.l)
                        .frame(height: theme.control)
                        .testNode("notes.read", role: "text", label: "Reviewed")
                }
                button(.reviewed, "Mark reviewed")
            }
            Group {
                if let scope = notes.kept?.scope, !scope.isEmpty { Text(scope).testNode("notes.scope", role: "text", label: scope) }
                if let problem = notes.problem { Text(problem).foregroundStyle(theme.dangerInk).testNode("notes.problem", role: "text", label: problem) }
            }
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, theme.spacing.l)
            .padding(.bottom, theme.spacing.s)
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
    }

    /// `isShown` keeps a button that cannot be pressed now.
    @ViewBuilder private func button(_ key: DocumentNotes.Key, _ label: String, isShown: Bool = false) -> some View {
        let isOn = notes.keys.contains(key)
        if isOn || isShown {
            Button { press(key.rawValue) } label: {
                Text(label)
                    .font(theme.ui)
                    .foregroundStyle(isOn ? theme.foreground : theme.muted)
                    .lineLimit(1)
                    .padding(.horizontal, theme.spacing.l)
                    .frame(height: theme.control)
                    .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(current == key.rawValue ? theme.selected : hovered == key && isOn ? theme.hover : .clear))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .focusable(false)
            .disabled(!isOn || notes.isBusy)
            .fixedSize()
            .onHover { hovered = $0 ? key : hovered == key ? nil : hovered }
            .testRow(key.rawValue, label: label, selected: false, focused: current == key.rawValue)
        }
    }
}
