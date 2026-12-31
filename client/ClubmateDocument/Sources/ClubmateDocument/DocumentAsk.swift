import Foundation

@MainActor
public final class DocumentAsk {
    weak var controller: DocumentController? {
        didSet { flush() }
    }

    private static let moves: Set<String> = ["back", "next", "asideOpen", "openFile"]

    private var pending: [@MainActor (DocumentController) async -> Void] = []
    private var posted: Task<Void, Never>?

    public init() {}

    public static func rejects(_ state: String?) -> Bool {
        guard let state else { return false }
        return (try? JSONDecoder().decode(State.self, from: Data(state.utf8)))?.reject != nil
    }

    private struct Event: Decodable {
        let op: String
    }

    private struct State: Decodable {
        struct Reject: Decodable {}

        let reject: Reject?
    }

    public func focus(_ target: String, urgent: Bool = false) {
        run { await $0.askFocus(target, urgent: urgent) }
    }

    public func menu(_ op: String) {
        run { await $0.askMenu(op) }
    }

    public func post(_ event: String, send: @escaping @MainActor () async -> Bool) {
        let op = (try? JSONDecoder().decode(Event.self, from: Data(event.utf8)))?.op ?? ""
        let moves = Self.moves.contains(op)
        let before = moves ? nil : posted
        let task = Task {
            await before?.value
            if await !send() { refused(event) }
        }
        if !moves { posted = task }
    }

    /// Saves the text that is still in the fields. False: there was none.
    public func commit() async -> Bool {
        await controller?.commitAsk() ?? 0 > 0
    }

    private var leaving = false

    public func prepareBack() async -> Bool {
        guard !leaving else { return false }
        guard let controller else { return true }
        leaving = true
        defer { leaving = false }
        guard await controller.commitAsk() != nil else { return false }
        await posted?.value
        return controller === self.controller
    }

    private func refused(_ event: String) {
        run { await $0.askRefused(event) }
    }

    public func takeFocus() {
        run { await $0.takeFocus() }
    }

    private func run(_ step: @escaping @MainActor (DocumentController) async -> Void) {
        pending.append(step)
        flush()
    }

    private func flush() {
        guard let controller, !pending.isEmpty else { return }
        let steps = pending
        pending = []
        Task {
            for step in steps { await step(controller) }
        }
    }
}
