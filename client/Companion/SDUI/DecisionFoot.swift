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

struct DecisionFoot: View {
    let decision: Decision
    let buttons: [SDUINode]
    let failed: String?
    let context: SDUIContext
    let pad: Bool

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
                ForEach(Array(form.fields.enumerated()), id: \.offset) { _, field in
                    SDUINodeView(node: field, context: context)
                }
                row(form.sends.map(\.button))
            } else if pad {
                row(buttons)
            } else {
                row(Array(buttons.prefix(1)))
                row(Array(buttons.dropFirst()))
            }
        }
        .environment(\.sduiWideButtons, true)
        .dynamicTypeSize(...DynamicTypeSize.accessibility1)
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
