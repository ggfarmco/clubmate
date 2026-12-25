import AppKit
import SwiftUI

import ClubmateKit

struct FormSheetHost: View {
    static let width: CGFloat = 560
    static let cancelAction = "cancel"
    static let cancelHint = "⎋"
    static let windowID = NSUserInterfaceItemIdentifier("clubmate.formSheet")

    let node: SDUINode

    @State private var shown = true
    @State private var room = CGFloat.infinity
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.theme) private var paneTheme

    private var theme: Theme { paneTheme.withGutter() }

    var body: some View {
        Color.clear
            .frame(width: 0, height: 0)
            .sheet(isPresented: $shown, onDismiss: cancel) {
                FormNodeView(node: node)
                    .padding(.horizontal, theme.spacing.xl)
                    .padding(.vertical, theme.spacing.m)
                    .frame(width: Self.width)
                    .background(theme.surface3)
                    .onExitCommand { shown = false }
                    .environment(\.sduiDispatch, dispatch)
                    .environment(\.composerDrafts, drafts)
                    .environment(\.theme, theme)
                    .environment(\.formSheet, true)
                    .environment(\.keysRefocus, nil)
                    .environment(\.formSheetRoom, room)
                    .background(SheetWindowTag(id: Self.windowID) { room = $0 })
            }
    }

    private func cancel() {
        dispatch(node, .named(Self.cancelAction, .null))
    }
}

private struct FormSheetKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    @Entry var formSheetRoom = CGFloat.infinity

    var formSheet: Bool {
        get { self[FormSheetKey.self] }
        set { self[FormSheetKey.self] = newValue }
    }
}

struct SheetWindowTag: NSViewRepresentable {
    let id: NSUserInterfaceItemIdentifier
    var onRoom: (CGFloat) -> Void = { _ in }

    func makeNSView(context: Context) -> SheetWindowTagView {
        SheetWindowTagView(id: id, onRoom: onRoom)
    }

    func updateNSView(_ view: SheetWindowTagView, context: Context) {}
}

final class SheetWindowTagView: NSView {
    private let id: NSUserInterfaceItemIdentifier
    private let onRoom: (CGFloat) -> Void

    init(id: NSUserInterfaceItemIdentifier, onRoom: @escaping (CGFloat) -> Void) {
        self.id = id
        self.onRoom = onRoom
        super.init(frame: .zero)
    }

    required init?(coder: NSCoder) {
        nil
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        window?.identifier = id
        DispatchQueue.main.async { [weak self] in
            guard let self, let parent = window?.sheetParent else { return }
            onRoom(parent.contentLayoutRect.height)
        }
    }
}
