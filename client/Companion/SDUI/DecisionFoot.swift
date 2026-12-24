import SwiftUI

import CompanionKit

@MainActor
@Observable
final class SDUISends {
    private(set) var node: String?
    private(set) var failed: String?
    private(set) var answered: [String] = []

    func start(_ node: String) {
        self.node = node
        failed = nil
    }

    func end(_ node: String, failed: String? = nil) {
        guard self.node == node else { return }
        self.node = nil
        self.failed = failed
        if failed == nil { answered = [node] + answered.prefix(1) }
    }
}

struct DecisionOwnPage: View {
    let node: SDUINode
    let decision: Decision
    let context: SDUIContext

    @State private var desk = DecisionDesk(page: true)
    @State private var form = SDUIFormState()
    @Environment(SDUISends.self) private var sends: SDUISends?

    private var sending: String? {
        sends?.node.flatMap { decision.button($0)?.string("sending") == nil ? nil : $0 }
    }

    var body: some View {
        DecisionPage(decision: decision, context: context)
            .environment(desk)
            .environment(\.sduiForm, form)
            .onChange(of: node, initial: true) {
                form.update(node, context: context)
                desk.show(decision)
            }
            .onChange(of: sending) { _, now in desk.sending = now }
            .onChange(of: sends?.answered) { _, answered in
                if let id = answered?.first, decision.button(id)?.bool("withForm") == true { form.clear() }
            }
            .task {
                try? await Task.sleep(for: DecisionGuard.hold)
                guard !Task.isCancelled else { return }
                desk.settle(decision.key)
            }
            .holdsScreen(when: form.unsent)
    }
}

extension [SDUINode] {
    var wholeRows: Int { count == 4 ? 2 : 1 }
}

struct DecisionFoot: View {
    let decision: Decision
    let buttons: [SDUINode]
    let failed: String?
    let context: SDUIContext
    let pad: Bool
    let room: Double

    private static let askedPart = 0.4

    @State private var askedHeight = 0.0
    @Environment(\.dynamicTypeSize) private var size
    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let failed {
                Label(failed, systemImage: "exclamationmark.circle")
                    .font(.subheadline)
                    .foregroundStyle(Color.dangerInk)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(failed)
                    .accessibilityIdentifier("decision.error")
            }
            if decision.left != nil {
                Button { navigation?.pop() } label: {
                    SDUIButtonLabel(label: "Back to \(navigation?.belowTitle ?? decision.back)", icon: nil, variant: "secondary", iconOnly: false, loading: nil, fill: true)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("decision.leave")
            } else if let form = decision.form {
                HStack(alignment: .firstTextBaseline) {
                    Text(form.title ?? "")
                        .font(.headline)
                    Spacer(minLength: 12)
                    if let cancel = decision.cancel {
                        Button(cancel.label) { context.run { await $0.fire(cancel.node, .click) } }
                            .tint(Color.accent)
                            .frame(minHeight: 32)
                            .contentShape(.rect)
                    }
                }
                if !form.leads.isEmpty || form.fields.contains(where: { !typed($0) }) {
                    ScrollView {
                        asked(form)
                            .onGeometryChange(for: Double.self) { $0.size.height } action: { askedHeight = $0 }
                    }
                    .scrollBounceBehavior(.basedOnSize)
                    .frame(height: min(askedHeight, room * Self.askedPart))
                }
                fields(form.fields.filter(typed))
                row(form.sends.map(\.button))
            } else if pad {
                row(buttons)
            } else {
                each(Array(buttons.prefix(buttons.wholeRows)))
                row(Array(buttons.dropFirst(buttons.wholeRows)))
            }
        }
        .environment(\.sduiWideButtons, true)
        .dynamicTypeSize(...DynamicTypeSize.accessibility1)
    }

    private func typed(_ field: SDUINode) -> Bool { field.type == "textField" }

    private func asked(_ form: DecisionForm) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(form.leads.enumerated()), id: \.offset) { _, lead in
                Text(lead)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .fixedSize(horizontal: false, vertical: true)
            }
            fields(form.fields.filter { !typed($0) })
        }
    }

    private func fields(_ fields: [SDUINode]) -> some View {
        ForEach(Array(fields.enumerated()), id: \.offset) { _, field in
            SDUINodeView(node: field, context: context)
        }
    }

    @ViewBuilder
    private func row(_ buttons: [SDUINode]) -> some View {
        if size.isAccessibilitySize {
            VStack(spacing: 10) { each(buttons) }
        } else if !buttons.isEmpty {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 10) { each(buttons) }
                VStack(spacing: 10) { each(buttons) }
            }
        }
    }

    private func each(_ buttons: [SDUINode]) -> some View {
        ForEach(Array(buttons.enumerated()), id: \.offset) { _, node in
            SDUINodeView(node: node, context: context)
        }
    }
}
