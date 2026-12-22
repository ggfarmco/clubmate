import CoreGraphics
import Foundation
import Observation

@MainActor
@Observable
final class SlotCell {
    private(set) var view: SlotView?
    private(set) var present = false
    private(set) var open = false
    private(set) var surface: String?
    private(set) var textFieldID: String?
    private(set) var hasComposer = false
    private(set) var tabs: SDUINode?
    @ObservationIgnored private(set) var seen = false
    @ObservationIgnored private var tracked: Set<SlotFact> = []
    @ObservationIgnored private var tree: SDUINode?

    func set(_ view: SlotView?) {
        guard self.view != view else { return }
        self.view = view
        tree = view?.tree
        if view != nil { seen = true }
        if present != (view != nil) { present = view != nil }
        let open = view.map(Popups.isOpen) ?? false
        if self.open != open { self.open = open }
        refresh(tracked)
    }

    func track(_ fact: SlotFact) {
        guard tracked.insert(fact).inserted else { return }
        refresh([fact])
    }

    private func refresh(_ facts: Set<SlotFact>) {
        if facts.contains(.surface) {
            let surface = tree?.surfaceSessionID
            if self.surface != surface { self.surface = surface }
        }
        if facts.contains(.textField) {
            let textFieldID = tree?.firstTextFieldID
            if self.textFieldID != textFieldID { self.textFieldID = textFieldID }
        }
        if facts.contains(.composer) {
            let hasComposer = tree?.hasComposer ?? false
            if self.hasComposer != hasComposer { self.hasComposer = hasComposer }
        }
        if facts.contains(.tabs) {
            let tabs = tree?.firstTabs
            if self.tabs != tabs { self.tabs = tabs }
        }
    }
}

enum SlotFact: Hashable {
    case surface
    case textField
    case composer
    case tabs
}
