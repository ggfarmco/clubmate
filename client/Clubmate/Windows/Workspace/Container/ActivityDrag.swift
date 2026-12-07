import AppKit
import SwiftUI

import ClubmateKit

enum ActivityDrag {
    static let identifier = "app.clubmate.activity"
    static let type = NSPasteboard.PasteboardType(identifier)

    @MainActor
    static func begin(_ activity: String, in store: WorkspaceUIStore) -> NSItemProvider {
        store.beginDrag(activity)
        Task { @MainActor [weak store] in
            try? await Task.sleep(for: .milliseconds(400))
            while NSEvent.pressedMouseButtons & 1 != 0 { try? await Task.sleep(for: .milliseconds(100)) }
            try? await Task.sleep(for: .milliseconds(300))
            store?.endDrag()
        }
        let provider = NSItemProvider()
        provider.registerDataRepresentation(forTypeIdentifier: identifier, visibility: .ownProcess) { done in
            done(Data(activity.utf8), nil)
            return nil
        }
        return provider
    }
}

struct ActivityDropTarget: NSViewRepresentable {
    let store: WorkspaceUIStore
    let part: PartID
    let flash: (ContainerNote?) -> Void

    func makeNSView(context: Context) -> ActivityDropView {
        let view = ActivityDropView()
        view.registerForDraggedTypes([ActivityDrag.type])
        return view
    }

    func updateNSView(_ view: ActivityDropView, context: Context) {
        view.store = store
        view.part = part
        view.flash = flash
        view.capturing = store.dragging != nil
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

    override func draggingUpdated(_ sender: any NSDraggingInfo) -> NSDragOperation {
        guard let activity = activity(sender) else { return [] }
        store?.hover(part, activity: activity)
        return .generic
    }

    override func draggingExited(_ sender: (any NSDraggingInfo)?) {
        if store?.dropTarget == part { store?.hover(nil) }
    }

    override func performDragOperation(_ sender: any NSDraggingInfo) -> Bool {
        guard let activity = activity(sender), let store else { return false }
        flash(store.drop(activity, on: part))
        return true
    }

    override func draggingEnded(_ sender: any NSDraggingInfo) {
        store?.endDrag()
    }
}
