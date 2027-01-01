import ClubmateDocument

/// The documents that are on the screen, the newest last. ⌘F finds in the one that no sheet covers.
@MainActor
final class VisibleFinds {
    private var shown: [DocumentFind] = []

    var front: DocumentFind? { shown.last(where: \.isFront) }

    func set(_ find: DocumentFind, visible: Bool) {
        shown.removeAll { $0 === find }
        if visible { shown.append(find) }
    }
}
