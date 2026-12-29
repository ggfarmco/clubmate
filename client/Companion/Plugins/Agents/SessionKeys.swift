import SwiftUI

import CompanionKit

struct AlwaysAsk: Equatable {
    let option: String
    let nonce = UUID()
}

extension View {
    func sessionKeys(scope: String, enabled: Bool, pending: PermissionRequest?, answer: @escaping (PermissionRequest, String) -> Void, confirmAlways: @escaping (String) -> Void, send: (() -> Void)?, sendLabel: String = "Send", stop: (() -> Void)? = nil, panes: PaneKeys? = nil, help: (() -> Void)? = nil, result: KeyedAction? = nil) -> some View {
        modifier(SessionKeysModifier(scope: scope, enabled: enabled, pending: pending, answer: answer, confirmAlways: confirmAlways, send: send, sendLabel: sendLabel, stop: stop, panes: panes, help: help, result: result))
    }
}

struct SessionKeysModifier: ViewModifier {
    let scope: String
    let enabled: Bool
    let pending: PermissionRequest?
    let answer: (PermissionRequest, String) -> Void
    let confirmAlways: (String) -> Void
    let send: (() -> Void)?
    let sendLabel: String
    let stop: (() -> Void)?
    let panes: PaneKeys?
    let help: (() -> Void)?
    let result: KeyedAction?
    @State private var answered: String?
    @State private var armed: String?

    func body(content: Content) -> some View {
        content
            .modifier(SessionKeysRegistration(keys: SessionKeyActions(scope: scope + "|" + (pending?.id ?? ""), enabled: enabled, answers: answers, send: send.map { KeyedAction(label: sendLabel, run: $0) }, stop: stop.map { KeyedAction(label: "Stop", run: $0) }, panes: panes, help: help.map { KeyedAction(label: "Transcript Keys", run: $0) }, result: result)))
            .task(id: pending?.id) {
                armed = nil
                try? await Task.sleep(for: .milliseconds(600))
                armed = pending?.id
            }
    }

    private var answers: [Int: KeyedAction] {
        guard let pending, pending.id != answered, pending.id == armed else { return [:] }
        var out: [Int: KeyedAction] = [:]
        for digit in 1...PermissionRequest.keyCount {
            guard let option = pending.keyed(digit) else { continue }
            out[digit] = KeyedAction(label: option.label) {
                if option.kind == .allowAlways {
                    confirmAlways(option.id)
                } else {
                    answered = pending.id
                    answer(pending, option.id)
                }
            }
        }
        return out
    }
}
