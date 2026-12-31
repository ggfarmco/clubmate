import AppKit

import ClubmateKit
import ClubmateProtocol

/// The QR code of an invitation for another person. The link comes in the answer to a press and is kept nowhere.
@MainActor
enum InvitationCode {
    private static let side = 240
    private static let margin = 12

    static func show(_ link: String) async {
        let alert = NSAlert()
        alert.messageText = "Scan with Clubmate"
        alert.informativeText = "One use · 24 h. Only you can approve the request."
        if let code = QRCode.image(link, minSide: side) {
            let view = NSImageView(frame: NSRect(x: 0, y: 0, width: side + 2 * margin, height: side + 2 * margin))
            view.image = NSImage(cgImage: code, size: NSSize(width: side, height: side))
            // A scanner needs the light margin, also in the dark theme.
            view.wantsLayer = true
            view.layer?.backgroundColor = .white
            view.layer?.cornerRadius = CGFloat(margin)
            view.setAccessibilityLabel("QR code of the invitation")
            alert.accessoryView = view
        } else {
            alert.informativeText = "The QR code could not be made. Copy the invitation instead."
        }
        let done = alert.addButton(withTitle: "Done")
        let escape = LocalEvents.monitor(.keyDown) { event in
            guard event.window === alert.window, event.charactersIgnoringModifiers == "\u{1b}" else { return false }
            done.performClick(nil)
            return true
        }
        defer { escape.map(NSEvent.removeMonitor) }
        guard let window = NSApp.promptWindow else {
            if !TestMode.current { alert.runModal() }
            return
        }
        await alert.beginSheetModal(for: window)
    }
}
