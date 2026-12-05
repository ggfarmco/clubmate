import Foundation

@MainActor
public final class DocumentAsk {
    weak var controller: DocumentController? {
        didSet { flush() }
    }

    private var pending: [@MainActor (DocumentController) async -> Void] = []

    public init() {}

    public static func rejects(_ state: String?) -> Bool {
        guard let state else { return false }
        return (try? JSONDecoder().decode(State.self, from: Data(state.utf8)))?.reject != nil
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
