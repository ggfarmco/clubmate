import SwiftUI

import CompanionKit

struct ApprovalView: View {
    let approval: Approval
    let answer: (Bool) -> Void

    var body: some View {
        NavigationStack {
            List {
                Section {
                    VStack(alignment: .leading, spacing: 8) {
                        Text(approval.question)
                            .font(.title3.bold())
                            .accessibilityAddTraits(.isHeader)
                            .accessibilityIdentifier("approval.question")
                        Text("Denied in \(Text(timerInterval: Date.now...max(approval.until, .now), countsDown: true)) without an answer.")
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    }
                    .bareRow()
                }
                Section { facts(approval.facts) }
                if !approval.args.isEmpty {
                    Section("Arguments") { facts(approval.args) }
                }
                if let body = approval.body {
                    Section("Content") {
                        Text(verbatim: body)
                            .font(.mono(.footnote))
                            .textSelection(.enabled)
                            .accessibilityIdentifier("approval.body")
                    }
                }
            }
            .formList()
            .navigationTitle("Approval")
            .navigationBarTitleDisplayMode(.inline)
            .safeAreaInset(edge: .bottom) {
                HStack(spacing: 12) {
                    button("Deny", allow: false).buttonStyle(.glass)
                    button("Allow", allow: true).buttonStyle(.glassProminent)
                }
                .padding(.horizontal, 20)
                .padding(.bottom, 12)
            }
        }
        .interactiveDismissDisabled()
    }

    private func facts(_ facts: [Approval.Fact]) -> some View {
        ForEach(facts) { fact in
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: fact.id)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                Text(verbatim: fact.value)
                    .font(.mono(.callout))
                    .textSelection(.enabled)
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("approval." + fact.id)
        }
    }

    private func button(_ title: LocalizedStringKey, allow: Bool) -> some View {
        Button { answer(allow) } label: {
            Group { if allow { Text(title).prominentInk() } else { Text(title) } }
                .frame(maxWidth: .infinity, minHeight: 32)
        }
        .accessibilityIdentifier(allow ? "approval.allow" : "approval.deny")
    }
}

private struct ApprovalHost: View {
    let approvals: Approvals
    let closed: () -> Void

    var body: some View {
        // The computer can take a question back at any time: what is shown always comes from the list.
        Color.clear
            .sheet(item: Binding(get: { approvals.waiting.first }, set: { _ in }), onDismiss: { if approvals.waiting.isEmpty { closed() } }) { approval in
                ApprovalView(approval: approval) { approvals.answer(approval.id, allow: $0) }
            }
    }
}

/// A window of its own: a question has a minute at most, and any sheet of the app can be open.
@MainActor
final class ApprovalWindow {
    private var window: UIWindow?

    /// False when no window of the app is in front, so nobody could answer.
    func show(_ approvals: Approvals) -> Bool {
        if let scene = window?.windowScene, scene.activationState == .foregroundActive { return true }
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let scene = scenes.first(where: { $0.activationState == .foregroundActive }) else { return false }
        let window = UIWindow(windowScene: scene)
        window.windowLevel = .alert
        window.overrideUserInterfaceStyle = scene.keyWindow?.traitCollection.userInterfaceStyle ?? .unspecified
        let host = UIHostingController(rootView: ApprovalHost(approvals: approvals) { [weak self] in self?.window = nil })
        host.view.backgroundColor = .clear
        window.rootViewController = host
        window.isHidden = false
        self.window = window
        return true
    }
}
