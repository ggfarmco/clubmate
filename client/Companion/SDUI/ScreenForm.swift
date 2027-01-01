import SwiftUI

import ClubmateShared
import CompanionKit

/// A form that fills a sheet or a page: its title row and its Cancel and submit row stand in the bar.
struct FormParts {
    let form: SDUINode
    let title: String?
    let cancel: SDUINode
    let submit: SDUINode
    /// A form with a frame has its title in the bar and its buttons under the fields.
    let frame: UIFormFrame?

    /// A long title, or one beside a long button, has no room in the bar: it stands above the form.
    var barTitle: String? {
        if frame != nil { return title }
        let (name, button) = ((title ?? "").count, (submit.string("label") ?? "").count)
        return name > 14 || button > 8 && name + button > Self.barRoom ? nil : title
    }

    private static let barRoom = 26

    /// A question without fields needs no half of the screen.
    var detents: Set<PresentationDetent> {
        if form.children.isEmpty { return [.height(100), .large] }
        return form.children.allSatisfy { $0.type == "text" } ? [.height(230), .large] : [.medium, .large]
    }

    /// A form that begins with a text field takes the keyboard while the field is empty.
    var firstField: String? { form.children.first { $0.type != "text" }.flatMap { $0.type == "textField" ? $0.id : nil } }

    init?(_ tree: SDUINode) {
        if let form = Self.form(in: tree), let frame = UIFormFrame(form) {
            (self.form, title, cancel, submit) = (frame.body, frame.title, frame.cancel, frame.submit)
            self.frame = frame
            return
        }
        guard let form = Self.form(in: tree), let foot = form.children.lastIndex(where: Self.isFoot),
              let cancel = form.children[foot].children.first(where: Self.dismisses), let submit = Self.submit(in: form.children[foot]) else { return nil }
        var body = form
        // Another way to send the form stays under its fields.
        body.children[foot].children.removeAll { $0.id == cancel.id || $0.id == submit.id }
        if body.children[foot].children.isEmpty { body.children.remove(at: foot) }
        title = body.children.first.flatMap(Self.title)
        if title != nil { body.children.removeFirst() }
        (self.form, self.cancel, self.submit) = (body, cancel, submit)
        frame = nil
    }

    private static func form(in tree: SDUINode) -> SDUINode? {
        if tree.type == "form" { return tree }
        return ["scroll", "keys"].contains(tree.type) && tree.children.count == 1 ? form(in: tree.children[0]) : nil
    }

    private static func isFoot(_ node: SDUINode) -> Bool {
        node.type == "stack" && node.string("direction") == "horizontal" && node.children.count > 1 && node.children.allSatisfy { $0.type == "button" } && node.children.contains(where: dismisses)
    }

    private static func submit(in foot: SDUINode) -> SDUINode? {
        let others = foot.children.filter { !dismisses($0) }
        return others.count == 1 ? others[0] : others.first { $0.string("variant") == "primary" }
    }

    fileprivate static func dismisses(_ button: SDUINode) -> Bool { button.string("action") == "dismiss" }

    fileprivate static func title(of row: SDUINode) -> String? {
        if row.type == "header", row.children.isEmpty { return row.string("title") }
        guard row.type == "stack", row.children.map(\.type) == ["icon", "text"], row.children[1].string("style") == "title" else { return nil }
        return row.children[1].string("text")
    }
}

struct ScreenForm: View {
    /// A second press in this time does nothing: the answer to the first one is on its way.
    private static let pause = Duration.seconds(3)
    private static let homeBar: CGFloat = 60

    let parts: FormParts
    let context: SDUIContext
    var cancel: (() -> Void)?
    var sent: () -> Void = {}
    @State private var state = SDUIFormState()
    @State private var sending = false
    @State private var narrow = false
    @State private var nameAway = false
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.objectQueue) private var queue
    @Environment(\.formSends) private var sends

    /// A narrow bar with large text folds a long name into its menu, so the button stands under the form.
    private var below: Bool { narrow && typeSize >= .xxLarge }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                QueueRows(entries: queue)
                    .padding(.horizontal, 16)
                if parts.barTitle == nil, let title = parts.title {
                    Text(title)
                        .font(.title3.weight(.semibold))
                        .padding(.horizontal, 16)
                }
                FormNode(node: parts.form, context: context, shared: state)
            }
            .padding(.vertical, 16)
            .environment(\.sduiInScroll, true)
            .environment(\.firstField, parts.firstField)
            .environment(\.nameRow, parts.frame?.nameRow.map { NameRow(id: $0) { nameAway = $0 } })
        }
        .modifier(ScrollMark(parts.frame == nil ? nil : Color.captionInk))
        .scrollDismissesKeyboard(.interactively)
        .background(parts.frame == nil ? Color.ground : .listGround)
        .onGeometryChange(for: Bool.self) { $0.size.width < 375 } action: { narrow = $0 }
        .safeAreaInset(edge: .bottom) {
            if let frame = parts.frame {
                foot(frame)
            } else if below {
                send.controlSize(.large).frame(maxWidth: .infinity).padding(.horizontal, 16).padding(.vertical, 8).background(Color.ground)
            }
        }
        .toolbar {
            if let cancel {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel", action: cancel) }
            }
            if let frame = parts.frame {
                ToolbarItem(placement: .principal) { barTitle(frame) }
            } else if !below {
                ToolbarItem(placement: .confirmationAction) { send }
            }
        }
        .task(id: sending) {
            guard sending else { return }
            try? await Task.sleep(for: Self.pause)
            sending = false
        }
        .onChange(of: parts.form) { sending = false }
    }

    private func barTitle(_ frame: UIFormFrame) -> some View {
        VStack(spacing: 0) {
            Text(frame.title).font(.headline)
            if nameAway, !frame.name.isEmpty {
                Text(frame.name).font(.caption).foregroundStyle(Color.captionInk)
            }
        }
        .lineLimit(1)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }

    private func foot(_ frame: UIFormFrame) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            if let problem = frame.problem {
                Text(problem).font(.subheadline).foregroundStyle(Color.dangerInk)
                    .accessibilityIdentifier(SDUINode.formProblem)
            }
            if !frame.notes.isEmpty {
                Text(frame.notes.compactMap { $0.string("text") }.map { $0.hasSuffix(".") ? $0 : $0 + "." }.joined(separator: " "))
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { buttons(frame) }
                VStack(spacing: 16) { buttons(frame) }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        // The page has an inset of its own at this edge, so the color cannot ignore the safe area and reaches below it.
        .background { Color.surface1.padding(.bottom, -Self.homeBar) }
        .overlay(alignment: .top) { Divider() }
        .environment(\.sduiForm, state)
        .environment(\.sduiInset, 0)
    }

    @ViewBuilder private func buttons(_ frame: UIFormFrame) -> some View {
        ForEach(frame.actions, id: \.id) { SDUINodeView(node: $0, context: context).fixedSize() }
        send.controlSize(.large).buttonSizing(.flexible).frame(maxWidth: .infinity, minHeight: 44)
    }

    @ViewBuilder private var send: some View {
        if sending || sends {
            ProgressView()
        } else {
            submit
        }
    }

    private var submit: some View {
        let off = state.unanswered || parts.submit.bool("disabled") == true
        let danger = parts.submit.string("variant") == "danger"
        return Button {
            sending = true
            state.submit()
            sent()
        } label: {
            Text(parts.submit.string("label") ?? "Save")
                .foregroundStyle(off ? AnyShapeStyle(.secondary) : AnyShapeStyle(danger ? Color.dangerInk : Color.onAccent))
        }
        .modifier(ProminentUnless(danger))
        .disabled(off)
        .accessibilityIdentifier("form.submit")
    }
}

private struct ProminentUnless: ViewModifier {
    let plain: Bool

    init(_ plain: Bool) { self.plain = plain }

    func body(content: Content) -> some View {
        if plain { content } else { content.buttonStyle(.glassProminent) }
    }
}

/// The form that a button asks with before it acts.
struct AskedForm: ViewModifier {
    let buttons: [SDUIChild]
    let context: SDUIContext
    @Binding var asked: String?

    private var parts: FormParts? {
        buttons.first { $0.id == asked }?.node.askedForm.flatMap(FormParts.init)
    }

    func body(content: Content) -> some View {
        content
            .sheet(isPresented: Binding(get: { asked != nil }, set: { if !$0 { asked = nil } })) {
                if let parts {
                    NavigationStack {
                        ScreenForm(parts: parts, context: context) { asked = nil } sent: { asked = nil }
                            .navigationTitle(parts.barTitle ?? "")
                            .navigationBarTitleDisplayMode(.inline)
                    }
                    .environment(\.objectQueue, [])
                    .environment(\.formSends, false)
                    .environment(\.sduiForm, nil)
                    .presentationDetents(parts.detents)
                }
            }
            .onChange(of: parts == nil) { _, gone in if gone { asked = nil } }
    }
}

extension SDUINode {
    /// A form with nothing to send, without its title and its Cancel: the bar of the sheet has them.
    var closing: SDUINode? {
        if type == "keys", children.count == 1, let inner = children[0].closing {
            var keys = self
            keys.children = [inner]
            return keys
        }
        guard type == "form", let last = children.last, FormParts.dismisses(last) else { return nil }
        var form = self
        form.children.removeLast()
        if form.children.first.flatMap(FormParts.title) != nil { form.children.removeFirst() }
        return form
    }

    var askedForm: SDUINode? { children.first { $0.type == "form" } }
}

extension EnvironmentValues {
    @Entry var firstField: String?
}
