import AppKit
import SwiftUI

import ClubmateKit

struct FormSheetHost: View {
    static let width: CGFloat = 560
    static let cancelAction = "cancel"
    static let cancelHint = "⎋"

    static func cancels(_ button: SDUINode) -> Bool {
        [cancelAction, SDUIPopover.dismissAction].contains(button.string("action"))
    }

    static func hint(_ button: SDUINode) -> String? { cancels(button) ? cancelHint : SDUIPopover.keyLabel(button) }

    static func sends(_ form: SDUINode) -> Bool { form.actionRow?.children.contains { $0.type == "button" && $0.bool("disabled") != true && $0.string("action") == nil } == true }

    static let windowID = NSUserInterfaceItemIdentifier("clubmate.formSheet")

    /// Nil while the form loads.
    let node: SDUINode?
    var routed = false
    var reason: String?
    var close: () -> Void = {}

    @State private var shown = true
    @State private var room = CGFloat.infinity
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.theme) private var paneTheme
    @Environment(\.focusRouter) private var router

    private var theme: Theme { paneTheme.withGutter() }

    var body: some View {
        Color.clear
            .frame(width: 0, height: 0)
            .sheet(isPresented: $shown, onDismiss: cancel) {
                VStack(spacing: theme.spacing.m) {
                    if let reason {
                        ScreenStrip(id: "screen.offline", text: reason, tone: theme.muted, action: nil)
                    }
                    content
                }
                    .padding(.horizontal, theme.spacing.xl)
                    .padding(.vertical, theme.spacing.m)
                    .frame(width: Self.width)
                    .background(theme.surface3)
                    .eventBanner(dispatch.banner)
                    .onExitCommand { shown = false }
                    .environment(\.sduiDispatch, dispatch)
                    .environment(\.composerDrafts, drafts)
                    .environment(\.theme, theme)
                    .environment(\.formSheet, true)
                    .environment(\.focusRouter, router)
                    .environment(\.keysRefocus, nil)
                    .environment(\.formSheetRoom, room)
                    .background(SheetWindowTag(id: Self.windowID) { room = $0 })
            }
    }

    @ViewBuilder private var content: some View {
        if let node {
            if node.type == "form" {
                FormNodeView(node: node)
            } else if node.type == "scroll", node.children.count == 1, let form = node.children.first, form.type == "form" {
                FormNodeView(node: form)
            } else {
                // A link sheet can also contain a header and rows to restore removed boards.
                SDUINodeView(node: node)
                    .environment(\.formSheet, false)
                    .frame(maxHeight: room)
            }
        } else {
            ProgressView()
                .controlSize(.small)
                .frame(maxWidth: .infinity, minHeight: theme.control * 4)
                .testNode("form.loading", role: "state", label: "loading")
        }
    }

    private func cancel() {
        guard !routed, let node else { return close() }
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
