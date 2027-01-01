import SwiftUI
import UIKit

extension EnvironmentValues {
    @Entry var documentHeld = false
}

/// Calls `done` when the push that shows the view has ended; with `again` also after each return to the view.
struct PushSettled: UIViewRepresentable {
    var again = false
    let done: () -> Void

    func makeUIView(context: Context) -> Probe {
        Probe(again: again, done: done)
    }

    func updateUIView(_ view: Probe, context: Context) {
        view.done = done
    }

    final class Probe: UIView {
        var done: () -> Void
        private let again: Bool
        private var waited = false

        init(again: Bool, done: @escaping () -> Void) {
            self.again = again
            self.done = done
            super.init(frame: .zero)
            isUserInteractionEnabled = false
        }

        required init?(coder: NSCoder) {
            nil
        }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            guard window != nil, again || !waited else { return }
            waited = true
            var responder = next
            while let current = responder, !(current is UIViewController) { responder = current.next }
            guard let coordinator = (responder as? UIViewController)?.transitionCoordinator else {
                return DispatchQueue.main.async { [weak self] in self?.done() }
            }
            coordinator.animate(alongsideTransition: nil) { [weak self, again] transition in
                if !again || !transition.isCancelled { self?.done() }
            }
        }
    }
}
