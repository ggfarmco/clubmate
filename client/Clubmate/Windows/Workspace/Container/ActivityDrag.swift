import AppKit
import SwiftUI

import ClubmateKit

enum ActivityDrag {
    static let identifier = "app.clubmate.activity"
    static let type = NSPasteboard.PasteboardType(identifier)

    @MainActor
    static func begin(_ activity: String, in store: WorkspaceUIStore) -> NSItemProvider {
        store.beginDrag(activity)
        whenReleased { [weak store] in store?.endDrag() }
        return provider(identifier, activity)
    }

    @MainActor
    static func whenReleased(_ done: @escaping @MainActor () -> Void) {
        Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(400))
            while NSEvent.pressedMouseButtons & 1 != 0 { try? await Task.sleep(for: .milliseconds(100)) }
            try? await Task.sleep(for: .milliseconds(300))
            done()
        }
    }

    static func provider(_ identifier: String, _ value: String) -> NSItemProvider {
        let provider = NSItemProvider()
        provider.registerDataRepresentation(forTypeIdentifier: identifier, visibility: .ownProcess) { done in
            done(Data(value.utf8), nil)
            return nil
        }
        return provider
    }
}

enum PartDrag {
    static let identifier = "app.clubmate.part"
    static let type = NSPasteboard.PasteboardType(identifier)

    @MainActor
    static func begin(_ part: PartID, in store: WorkspaceUIStore) -> NSItemProvider {
        store.beginMove(part)
        ActivityDrag.whenReleased { [weak store] in store?.endMove() }
        return ActivityDrag.provider(identifier, part)
    }

    static func part(_ info: any NSDraggingInfo) -> PartID? {
        info.draggingPasteboard.data(forType: type).map { String(decoding: $0, as: UTF8.self) }
    }
}

struct ActivityDropTarget: NSViewRepresentable {
    let store: WorkspaceUIStore
    let part: PartID
    let flash: (ContainerNote?) -> Void

    func makeNSView(context: Context) -> ActivityDropView {
        let view = ActivityDropView()
        view.registerForDraggedTypes([ActivityDrag.type, PartDrag.type])
        return view
    }

    func updateNSView(_ view: ActivityDropView, context: Context) {
        view.store = store
        view.part = part
        view.flash = flash
        view.capturing = store.dragging != nil || store.movingPart != nil
    }
}

final class ActivityDropView: NSView {
    var store: WorkspaceUIStore?
    var part: PartID = ""
    var flash: (ContainerNote?) -> Void = { _ in }
    var capturing = false

    override func hitTest(_ point: NSPoint) -> NSView? {
        capturing ? super.hitTest(point) : nil
    }

    private func activity(_ info: any NSDraggingInfo) -> String? {
        info.draggingPasteboard.data(forType: ActivityDrag.type).map { String(decoding: $0, as: UTF8.self) }
    }

    override func draggingEntered(_ sender: any NSDraggingInfo) -> NSDragOperation {
        draggingUpdated(sender)
    }

    private func zone(_ info: any NSDraggingInfo) -> PartMove {
        let point = convert(info.draggingLocation, from: nil)
        let top = isFlipped ? point.y : bounds.height - point.y
        return ContainerRules.dropZone(at: CGPoint(x: point.x, y: top), in: bounds.size, on: part)
    }

    override func draggingUpdated(_ sender: any NSDraggingInfo) -> NSDragOperation {
        if let moving = PartDrag.part(sender) {
            store?.hoverMove(zone(sender), of: moving)
            return .move
        }
        guard let activity = activity(sender) else { return [] }
        store?.hover(part, activity: activity)
        return .generic
    }

    override func draggingExited(_ sender: (any NSDraggingInfo)?) {
        if store?.dropTarget == part { store?.hover(nil) }
        if let target = store?.moveTarget, target.part == part { store?.hoverMove(nil) }
    }

    override func performDragOperation(_ sender: any NSDraggingInfo) -> Bool {
        if let moving = PartDrag.part(sender), let store {
            flash(store.move(moving, to: zone(sender)))
            return true
        }
        guard let activity = activity(sender), let store else { return false }
        flash(store.drop(activity, on: part))
        return true
    }

    override func draggingEnded(_ sender: any NSDraggingInfo) {
        store?.endDrag()
        store?.endMove()
    }
}

struct MoveDropTarget: NSViewRepresentable {
    let store: WorkspaceUIStore
    let target: PartMove
    let flash: (ContainerNote?) -> Void

    func makeNSView(context: Context) -> MoveDropView {
        let view = MoveDropView()
        view.registerForDraggedTypes([PartDrag.type])
        return view
    }

    func updateNSView(_ view: MoveDropView, context: Context) {
        view.store = store
        view.target = target
        view.flash = flash
        view.capturing = store.movingPart != nil
    }
}

final class MoveDropView: NSView {
    var store: WorkspaceUIStore?
    var target: PartMove = .newTab
    var flash: (ContainerNote?) -> Void = { _ in }
    var capturing = false

    override func hitTest(_ point: NSPoint) -> NSView? {
        capturing ? super.hitTest(point) : nil
    }

    override func draggingEntered(_ sender: any NSDraggingInfo) -> NSDragOperation {
        draggingUpdated(sender)
    }

    override func draggingUpdated(_ sender: any NSDraggingInfo) -> NSDragOperation {
        guard let moving = PartDrag.part(sender) else { return [] }
        store?.hoverMove(target, of: moving)
        return .move
    }

    override func draggingExited(_ sender: (any NSDraggingInfo)?) {
        if store?.moveTarget == target { store?.hoverMove(nil) }
    }

    override func performDragOperation(_ sender: any NSDraggingInfo) -> Bool {
        guard let moving = PartDrag.part(sender), let store else { return false }
        flash(store.move(moving, to: target))
        return true
    }

    override func draggingEnded(_ sender: any NSDraggingInfo) {
        store?.endMove()
    }
}
