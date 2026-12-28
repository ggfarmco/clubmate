import SwiftUI
import CompanionKit
import ClubmateProtocol

extension EnvironmentValues {
    @Entry var chatKeyboard: ChatKeyboard?
}

/// One per visible chat. A menu command asks the mounted control to perform
/// its current action, so it cannot retain an earlier draft or upload.
@MainActor
@Observable
final class ChatKeyboard {
    var sendLabel: String?
    var submission = 0
    var stop = 0
    var showHelp = false
    var leader = false
    var newer = 0
    var answer: Answer?
    var armed: String?
    var options: [Int: Choice] = [:]

    struct Answer: Equatable {
        let request: String
        let option: String
    }

    struct Choice: Equatable {
        let id: String
        let label: String
        let kind: PermissionKind
    }

    func actions(session: String, panes: PaneKeys?, canStop: Bool) -> SessionKeyActions {
        var answers: [Int: KeyedAction] = [:]
        if let request = armed {
            for (digit, choice) in options {
                answers[digit] = KeyedAction(label: choice.label) { [weak self] in
                    self?.pick(request, choice.id)
                }
            }
        }
        let send = sendLabel.map { label in
            KeyedAction(label: label) { [weak self] in self?.submission += 1 }
        }
        return SessionKeyActions(scope: session + "|" + (armed ?? ""), enabled: panes != nil, answers: answers,
            send: send, stop: canStop ? KeyedAction(label: "Stop") { [weak self] in self?.stop += 1 } : nil,
            panes: panes, help: KeyedAction(label: "Transcript Keys") { [weak self] in self?.showHelp = true })
    }

    func respond(_ key: String) {
        guard let armed else { return }
        let kind: PermissionKind = key == "y" ? .allowOnce : .rejectOnce
        let choice = Int(key).flatMap { options[$0] } ?? (key == "y" || key == "n" ? options.values.first { $0.kind == kind } : nil)
        if let choice { pick(armed, choice.id) }
    }

    private func pick(_ request: String, _ option: String) {
        guard request == armed, options.values.contains(where: { $0.id == option }) else { return }
        answer = Answer(request: request, option: option)
    }
}

extension AppNavigation {
    func jumpSession(_ command: TranscriptLeader) {
        guard let model, let key = workspaceKey else { return }
        let ids = screens?.screens(key)?.sessionIDs ?? []
        let id: String?
        switch command {
        case .jump(let index): id = ids.dropFirst(index - 1).first
        case .last: id = lastSession.flatMap { ids.contains($0) ? $0 : nil }
        case .needs(let direction):
            let waiting = model.needsYou().filter { $0.place == key }.compactMap { item -> String? in
                if case .session(let id) = item.destination { return id }
                return nil
            }
            id = SessionJumps.step(waiting, from: selected(.agents), by: direction)
        default: return
        }
        if let id { openSession(id) }
    }
}
