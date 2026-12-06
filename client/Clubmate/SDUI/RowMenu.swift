import AppKit
import SwiftUI

import ClubmateProtocol

final class RowMenuAnchor {
    weak var view: NSView?
}

final class RowMenuAnchorNSView: NSView {
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
}

struct RowMenuAnchorView: NSViewRepresentable {
    let anchor: RowMenuAnchor

    func makeNSView(context: Context) -> NSView {
        let view = RowMenuAnchorNSView()
        anchor.view = view
        return view
    }

    func updateNSView(_ view: NSView, context: Context) {
        anchor.view = view
    }
}

@MainActor
enum RowMenu {
    static let key = "m"

    static func popUp(_ entries: [SDUIMenuEntry], at anchor: NSView?, danger: Color, choose: @escaping (SDUIMenuEntry) -> Void) {
        guard let anchor, anchor.window != nil, !entries.isEmpty else { return }
        let menu = NSMenu()
        menu.autoenablesItems = false
        for (index, entry) in entries.enumerated() {
            if index > 0, entry.divider || entry.confirm != nil { menu.addItem(.separator()) }
            let item = NSMenuItem(title: entry.label, action: #selector(RowMenuTarget.fire(_:)), keyEquivalent: "")
            let target = RowMenuTarget { choose(entry) }
            item.target = target
            item.representedObject = target
            item.isEnabled = !entry.disabled
            if entry.red { item.attributedTitle = NSAttributedString(string: entry.label, attributes: [.foregroundColor: NSColor(danger)]) }
            menu.addItem(item)
        }
        menu.popUp(positioning: nil, at: NSPoint(x: 0, y: anchor.isFlipped ? anchor.bounds.maxY : anchor.bounds.minY), in: anchor)
    }
}

final class RowMenuTarget: NSObject {
    let action: () -> Void

    init(_ action: @escaping () -> Void) {
        self.action = action
    }

    @objc func fire(_ sender: Any?) {
        action()
    }
}
