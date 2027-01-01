import SwiftUI

import ClubmateClient
import ClubmateKit

/// Label and value in two columns.
private struct Facts: View {
    let rows: [(label: String, value: String)]

    @Environment(\.theme) private var theme

    var body: some View {
        Grid(alignment: .leading, horizontalSpacing: theme.spacing.l, verticalSpacing: theme.spacing.m) {
            ForEach(rows, id: \.label) { row in
                GridRow {
                    Text(row.label).foregroundStyle(theme.muted).frame(width: 104, alignment: .leading)
                    Text(row.value)
                        .foregroundStyle(theme.foreground)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(row.value)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
        .font(theme.ui)
    }
}

private struct CloseButton: View {
    let action: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Image(systemName: "xmark").foregroundStyle(theme.muted).frame(width: theme.control, height: theme.control).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .help("Close (⎋)")
        .accessibilityLabel("Close")
        .testNode("connections.close", role: "button", label: "Close")
    }
}

/// An invitation for this Mac: the link, what it gives, and Connect. Nothing connects before the button.
struct InvitationCard: View {
    let connecting: Connecting

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    var body: some View {
        @Bindable var connecting = connecting
        SettingsSurface {
            VStack(alignment: .leading, spacing: theme.spacing.xl) {
                HStack {
                    Text("Open invitation").font(theme.title).foregroundStyle(theme.foreground)
                    Spacer(minLength: theme.spacing.l)
                    CloseButton { connecting.close() }.settingsControl("Close") { connecting.close() }
                }
                HStack(spacing: theme.spacing.l) {
                    SettingsTextField(title: "Invitation", text: $connecting.text, prompt: "clubmate://pair", width: SettingsMetrics.width(theme), takesFocus: true, submit: connecting.connect)
                    SettingsButton(label: "Paste", icon: "doc.on.clipboard", action: paste)
                }
                .disabled(connecting.busy)
                if let trouble = connecting.trouble {
                    failed(trouble)
                } else if let offer = connecting.offer {
                    joins(offer)
                } else if let review = connecting.review {
                    ready(review)
                } else if connecting.busy {
                    ProgressView().controlSize(.small)
                } else {
                    SettingsCaption(connecting.selected.map { "Make a new invitation on \($0.name): Settings › Connections › Invite my device" } ?? "On the other computer choose Settings › Connections › Invite my device, then copy the invitation. On a server run clubmate server invite.")
                }
            }
            .padding(.horizontal, SettingsMetrics.inset)
            .padding(.vertical, theme.spacing.m)
        }
        .settingsRowAnchor("connections/invitation", title: "Open invitation", fills: false)
        .onExitCommand { connecting.close() }
    }

    private func ready(_ review: PairingReview) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            Rectangle().fill(theme.border).frame(height: 1)
            Facts(rows: [("For", InvitationWords.device), ("Computer", review.link.computerName), ("Access", InvitationWords.access)])
            if review.changesKey {
                warning("This computer has another key than before. Connect only if you made this invitation on \(review.link.computerName) yourself.")
            } else if review.replacesExisting {
                SettingsCaption("This Mac is already connected to \(review.link.computerName). The new connection takes the place of the old one.")
            }
            TimelineView(.periodic(from: .now, by: 1)) { context in
                SettingsCaption(review.link.expiresAt > context.date ? InvitationWords.limits : "This invitation has expired.")
            }
            HStack(spacing: theme.spacing.l) {
                Spacer(minLength: 0)
                if connecting.busy { ProgressView().controlSize(.small) }
                SettingsButton(label: "Cancel", kind: .ghost) { connecting.close() }
                SettingsButton(label: connecting.busy ? "Connecting" : "Connect", kind: .primary, safe: false) { connecting.connect() }
                    .disabled(connecting.busy)
            }
        }
    }

    private func joins(_ offer: JoinOffer) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            Rectangle().fill(theme.border).frame(height: 1)
            Text("Join \(offer.workspace)?").font(theme.title).foregroundStyle(theme.foreground)
            Facts(rows: [("Invited by", offer.from), ("Computer", offer.computer), ("Access", offer.access)])
            ForEach(offer.parts) { part in
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    Text(part.title).font(theme.strong).foregroundStyle(theme.foreground).lineLimit(1).truncationMode(.label).help(part.title)
                    Text(part.words).font(theme.ui).foregroundStyle(theme.text2).fixedSize(horizontal: false, vertical: true)
                }
            }
            SettingsCaption(InvitationWords.check(offer.from))
            HStack(spacing: theme.spacing.l) {
                Spacer(minLength: 0)
                if connecting.busy { ProgressView().controlSize(.small) }
                SettingsButton(label: "Cancel", kind: .ghost) { connecting.close() }
                SettingsButton(label: connecting.busy ? "Requesting" : "Request access", kind: .primary, safe: false) { connecting.connect() }
                    .disabled(connecting.busy)
            }
        }
        .testNode("connections.offer", role: "group", label: offer.workspace)
    }

    private func failed(_ trouble: InvitationFailure) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            Rectangle().fill(theme.border).frame(height: 1)
            HStack(spacing: theme.spacing.l) {
                Image(systemName: "exclamationmark.triangle").foregroundStyle(theme.dangerInk)
                Text(trouble.title).font(theme.strong).foregroundStyle(theme.foreground)
            }
            Text(trouble.detail)
                .font(theme.ui)
                .foregroundStyle(theme.text2)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
            HStack {
                Spacer(minLength: 0)
                SettingsButton(label: label(trouble.next)) {
                    switch trouble.next {
                    case .newInvitation: paste()
                    case .update: app.updates.check()
                    case .again: connecting.again()
                    }
                }
            }
        }
        .testNode("connections.trouble", role: "notice", label: trouble.title)
    }

    private func label(_ next: InvitationFailure.Next) -> String {
        switch next {
        case .newInvitation: "Paste another invitation"
        case .update: "Check for updates"
        case .again: "Try again"
        }
    }

    private func warning(_ text: String) -> some View {
        Label(text, systemImage: "exclamationmark.triangle")
            .font(theme.ui)
            .foregroundStyle(theme.warningInk)
            .fixedSize(horizontal: false, vertical: true)
    }

    private func paste() {
        connecting.paste(Clipboard.board.string(forType: .string))
    }
}

/// The QR code of an invitation, of the confirmation of this Mac or of its public key.
struct CodeSheet: View {
    static let appStore = URL(string: "https://apps.apple.com/app/clm-companion/id6840999124")!

    let model: RemoteDevicesModel
    let presenter: String

    @State private var copied = false
    @State private var cursor: Action?
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private enum Action {
        case renew, copy, store, connections, close
    }

    private var kind: RemoteCode.Kind { model.asked }

    private var actions: [Action] {
        var actions: [Action] = []
        if let code = model.code {
            if code.isExpired(now: .now) {
                if !model.busy { actions.append(.renew) }
            } else if code.kind == .invite {
                actions += [.copy, .store]
            }
        }
        if model.error != nil, presenter != RemoteDevicesModel.settingsPresenter { actions.append(.connections) }
        return actions + [.close]
    }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xxl) {
            HStack {
                Text(title).font(theme.heading).foregroundStyle(theme.foreground)
                Spacer(minLength: theme.spacing.l)
                CloseButton(action: close).panelCursor(cursor == .close, theme)
            }
            if let code = model.code {
                Facts(rows: facts)
                Rectangle().fill(theme.border).frame(height: 1)
                TimelineView(.periodic(from: .now, by: 1)) { context in
                    HStack(alignment: .center, spacing: 20) {
                        image.opacity(code.isExpired(now: context.date) ? 0.15 : 1)
                        words(code, context.date)
                    }
                }
                if code.kind == .invite {
                    Label("Keep this private. Anyone with it gets owner access.", systemImage: "exclamationmark.triangle")
                        .font(theme.ui)
                        .foregroundStyle(theme.warningInk)
                }
            } else if model.busy {
                ProgressView().controlSize(.small)
            }
            if let error = model.error {
                Text(error)
                    .font(theme.ui)
                    .foregroundStyle(theme.dangerInk)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                if presenter != RemoteDevicesModel.settingsPresenter {
                    HStack {
                        Spacer(minLength: 0)
                        CardButton(label: "Open Connections") { run(.connections) }
                            .panelCursor(cursor == .connections, theme)
                    }
                }
            }
        }
        .padding(20)
        .frame(width: 540, alignment: .topLeading)
        .background(theme.surface3)
        .onExitCommand(perform: close)
        .keyMonitor(active: true, handle: handle)
        .onDisappear(perform: close)
        .testNode("connections.code", role: "sheet", label: title)
    }

    private func close() {
        Task { await model.done(in: presenter) }
    }

    private func run(_ action: Action) {
        switch action {
        case .renew: Task { await model.show(kind, in: presenter) }
        case .copy:
            guard let code = model.code else { return }
            Clipboard.copy(code.link)
            copied = true
        case .store: NSWorkspace.shared.open(Self.appStore)
        case .connections:
            close()
            app.showConnections()
        case .close: close()
        }
    }

    /// Tab goes over the buttons, also when macOS keeps it for text fields.
    private func handle(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift]), actions = actions
        let at = cursor.flatMap(actions.firstIndex)
        switch event.keyCode {
        case 48 where flags.isEmpty: cursor = actions[at.map { ($0 + 1) % actions.count } ?? 0]
        case 48 where flags == .shift: cursor = actions[((at ?? 0) + actions.count - 1) % actions.count]
        case 36, 49, 76:
            guard flags.isEmpty, let at else { return false }
            run(actions[at])
        default: return false
        }
        return true
    }

    private var title: String {
        switch kind {
        case .invite: "New invitation"
        case .confirm: "Confirm this Mac"
        case .key: "Give a phone the key of this Mac"
        }
    }

    private var facts: [(label: String, value: String)] {
        let who = switch kind {
        case .invite: InvitationWords.device
        case .confirm: "A phone that was paired before"
        case .key: "A phone that is paired now"
        }
        return [("For", who), ("Computer", model.macName), ("Access", kind == .invite ? InvitationWords.access : "No new access")]
    }

    private func words(_ code: RemoteCode, _ now: Date) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            if code.isExpired(now: now) {
                Text(code.kind == .invite ? "Invitation expired" : "Code expired").font(theme.title).foregroundStyle(theme.dangerInk)
                CardButton(label: code.kind == .invite ? "New invitation" : "New code") { run(.renew) }
                    .disabled(model.busy)
                    .panelCursor(cursor == .renew, theme)
            } else {
                Text(limit(code, now)).font(theme.title.monospacedDigit()).foregroundStyle(theme.foreground)
                Text(advice(code.kind))
                    .font(theme.ui)
                    .foregroundStyle(theme.text2)
                    .fixedSize(horizontal: false, vertical: true)
                if code.kind == .invite {
                    CardButton(label: copied ? "Copied" : "Copy invitation", icon: copied ? "checkmark" : "doc.on.doc", tone: .primary) { run(.copy) }
                    .panelCursor(cursor == .copy, theme)
                    .onChange(of: code) { copied = false }
                    Button { run(.store) } label: {
                        Text("No Clubmate on the phone yet? Get it on the App Store \(Image(systemName: "arrow.up.right"))")
                            .fixedSize(horizontal: false, vertical: true)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.accentInk)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .panelCursor(cursor == .store, theme)
                    .help(Self.appStore.absoluteString)
                    .pointerStyle(.link)
                }
            }
        }
        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
    }

    private func limit(_ code: RemoteCode, _ now: Date) -> String {
        guard let left = code.countdown(now: now) else { return "No time limit" }
        return code.kind == .invite ? "One use · \(left) left" : "\(left) left"
    }

    private func advice(_ kind: RemoteCode.Kind) -> String {
        switch kind {
        case .invite: "Scan or paste this invitation on your own device. No call needed."
        case .confirm: "Scan this code in Clubmate on that phone. The phone must be in the Tailscale network of this Mac."
        case .key: "Scan this code in Clubmate on the phone that says it has no key of this Mac."
        }
    }

    @ViewBuilder private var image: some View {
        Group {
            if let qr = model.qr {
                Image(decorative: qr, scale: 1).interpolation(.none).resizable()
            } else {
                Text("QR code unavailable").font(.caption).foregroundStyle(.black)
            }
        }
        .frame(width: 152, height: 152)
        .padding(8)
        .background(.white, in: RoundedRectangle(cornerRadius: theme.radius.l))
    }
}
