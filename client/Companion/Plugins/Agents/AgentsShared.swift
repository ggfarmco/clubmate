import SwiftUI

import CompanionKit

struct SessionGlyphView: View {
    let glyph: SessionGlyph
    var size: CGFloat = 28
    var muted = false
    var review = false

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: size * 0.5, weight: .semibold))
            .foregroundStyle(muted ? Color.captionInk : foreground)
            .frame(width: size, height: size)
            .background(muted ? Color.chipFill : background, in: shape)
            .accessibilityHidden(true)
    }

    private var shape: AnyShape {
        glyph == .step ? AnyShape(.rect(cornerRadius: size * 0.22)) : AnyShape(.circle)
    }

    private var symbol: String {
        if review, glyph == .permission { return "exclamationmark.shield.fill" }
        return switch glyph {
        case .connect: "folder.fill.badge.plus"
        case .permission: "hand.raised.fill"
        case .question: "questionmark.bubble.fill"
        case .step: "dollarsign"
        case .cap: "exclamationmark"
        case .childWaiting: "exclamationmark"
        case .asksParent: "arrow.up"
        case .running: "play.fill"
        case .stopped: "xmark"
        case .paused: "pause.fill"
        case .review: "eye"
        case .open, .done: "checkmark"
        case .closed: "archivebox"
        case .aside: "bubble.left.and.bubble.right"
        case .gate: "exclamationmark"
        case .held: "shield.fill"
        case .slotWait: "hourglass"
        case .landing: "arrow.down.to.line"
        case .trust: "exclamationmark.shield.fill"
        case .talk: "text.bubble.fill"
        }
    }

    private var foreground: Color {
        switch glyph {
        case .connect, .permission, .question, .step, .cap, .gate, .trust, .talk: Color.onWarning
        case .childWaiting: Color.warningInk
        case .asksParent, .running, .review, .held, .landing: .accent
        case .stopped: Color.dangerInk
        case .open: Color.successInk
        case .paused, .done, .closed, .aside, .slotWait: Color.captionInk
        }
    }

    private var background: Color {
        switch glyph {
        case .connect, .permission, .question, .step, .cap, .gate, .trust, .talk: Color.warning
        case .childWaiting: Color.warning.opacity(0.18)
        case .asksParent, .running, .review, .held, .landing: Color.accentWash
        case .stopped: Color.dangerInk.opacity(0.18)
        case .paused, .open, .done, .closed, .aside, .slotWait: Color.chipFill
        }
    }
}

struct ConnectionUnavailableView: View {
    let connection: ComputerConnection
    @Environment(ClientHost.self) private var host
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        switch connection.state {
        case .unauthorized:
            ContentUnavailableView {
                Label(connection.revokedBy == nil ? "Pairing Lost" : "Access Revoked", systemImage: "lock.slash")
            } description: {
                Text((connection.revokedBy == nil ? "This device can't prove its pairing with \(connection.computer.name)." : "\(connection.computer.name) no longer accepts this \(ClientHost.device.product).") + " Pair it again: \(connection.computer.pairingStep) For a workspace of another person, ask them for a new invitation.")
            } actions: {
                Button { navigation.showingAddComputer = true } label: { Text("Pair Again").prominentInk() }
                    .buttonStyle(.glassProminent)
            }
        case .offline(let reason) where connection.isCut:
            ContentUnavailableView {
                Label("\(connection.computer.name) Is Offline", systemImage: "wifi.slash")
            } description: {
                Text(reason ?? "Check that the \(connection.computer.word) is awake and Tailscale is connected.")
            } actions: {
                Button("Try Again") {
                    connection.reconnectNow()
                    host.retry(connection.computer.id)
                }
                    .buttonStyle(.glass)
            }
        case .offline, .connecting, .online:
            ProgressView("Connecting to \(connection.computer.name)")
        }
    }
}

struct DockCard<Content: View>: View {
    var neutral = false
    var top: CGFloat = 16
    @ViewBuilder let content: Content

    var body: some View {
        content
            .padding(.horizontal, neutral ? 0 : 16)
            .padding(.bottom, neutral ? 0 : 16)
            .padding(.top, neutral ? 0 : top)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background {
                RoundedRectangle(cornerRadius: 20)
                    .fill(Color.surface1)
                    .overlay(RoundedRectangle(cornerRadius: 20).fill(Color.warning.opacity(neutral ? 0 : 0.10)))
            }
            .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(neutral ? .clear : Color.warning.opacity(0.55), lineWidth: 1))
    }
}

struct DockBadge: View {
    let symbol: String
    var square = false

    var body: some View {
        Image(systemName: symbol)
            .font(.footnote.weight(.bold))
            .foregroundStyle(Color.onAccent)
            .frame(width: 28, height: 28)
            .background(Color.warning, in: square ? AnyShape(.rect(cornerRadius: 7)) : AnyShape(.circle))
    }
}

struct PlainCapsule: View {
    let title: String
    let tint: Color
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.headline)
                .lineLimit(1)
                .minimumScaleFactor(0.8)
                .frame(maxWidth: .infinity, minHeight: 44)
                .foregroundStyle(tint)
                .background(Color.surface2, in: .capsule)
                .contentShape(.capsule)
        }
        .buttonStyle(.plain)
    }
}

struct ChoiceRow: View {
    let title: String
    var detail: String?
    let symbol: String?
    let selected: Bool
    var muted = false
    var aside: AsideState?

    static func symbol(multi: Bool, selected: Bool) -> String {
        guard selected else { return "circle" }
        return multi ? "checkmark.circle.fill" : "circle.inset.filled"
    }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            if let symbol {
                Image(systemName: symbol)
                    .foregroundStyle(symbol == "circle" ? Color.captionInk : Color.accent)
            }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(title)
                        .font(.headline)
                        .foregroundStyle(muted ? Color.captionInk : Color.primary)
                    if let aside {
                        AsideGlyph(state: aside)
                    }
                }
                if let detail, !detail.isEmpty {
                    Text(detail)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        .padding(.vertical, 4)
        .background(selected ? Color.selectedRow : .clear, in: .rect(cornerRadius: 14))
        .background(Color.surface2, in: .rect(cornerRadius: 14))
        .contentShape(.rect)
    }
}

struct PrimaryCapsule: View {
    let title: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.headline)
                .frame(maxWidth: .infinity, minHeight: 50)
                .foregroundStyle(Color.onAccent)
                .background(Color.accent, in: .capsule)
                .contentShape(.capsule)
        }
        .buttonStyle(.plain)
    }
}

struct RepoName: View {
    let name: String
    var font: Font = .body

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "folder")
                .font(.subheadline)
                .foregroundStyle(Color.captionInk)
            Text(name)
                .font(font)
                .lineLimit(1)
                .truncationMode(.middle)
        }
    }
}

struct PaneBar: View {
    let label: String
    let id: String

    var body: some View {
        Capsule()
            .fill(Color.accent)
            .frame(width: 2)
            .padding(.vertical, 8)
            .accessibilityElement()
            .accessibilityLabel(label)
            .accessibilityIdentifier(id)
    }
}

struct OpenCountChip: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.caption.weight(.semibold))
            .foregroundStyle(Color.warningInk)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 8)
            .frame(minHeight: 20)
            .overlay(Capsule().strokeBorder(Color.warning.opacity(0.55), lineWidth: 1.5))
    }
}

struct OpenHeaderChip: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.caption.weight(.semibold))
            .foregroundStyle(Color.captionInk)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 9)
            .frame(minHeight: 22)
            .background(Color.surface2, in: .capsule)
    }
}

struct OpenNumber: View {
    let number: Int
    let done: Bool

    var body: some View {
        Text("\(number)")
            .font(.caption.weight(.semibold))
            .foregroundStyle(done ? Color.successInk : Color.captionInk)
            .frame(width: 22, height: 22)
            .background(done ? Color.success.opacity(0.14) : .clear, in: .circle)
            .overlay(Circle().strokeBorder(done ? Color.success.opacity(0.55) : Color.border, lineWidth: 1.5))
    }
}

struct OpenChoices: View {
    let item: OpenItem
    @Binding var draft: OpenDraft
    var focused: FocusState<String?>.Binding
    @Environment(\.asideEntry) private var asideEntry

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(item.options) { option in
                let selected = draft.picks[item.id, default: []].contains(option.label)
                let anchor = AsideAnchor(open: item.id, option: option.label)
                Button {
                    draft.pick(option, in: item)
                } label: {
                    ChoiceRow(title: option.label, detail: option.description, symbol: ChoiceRow.symbol(multi: item.multiSelect, selected: selected), selected: selected, aside: asideEntry?.mark(anchor))
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(selected ? .isSelected : [])
                .optionMenu(anchor, title: option.label, detail: option.description)
            }
            let open = draft.opened.contains(item.id)
            Button {
                draft.toggleOther(item)
                focused.wrappedValue = open ? nil : item.id
            } label: {
                ChoiceRow(title: "Other", symbol: ChoiceRow.symbol(multi: item.multiSelect, selected: open), selected: open, muted: true)
            }
            .buttonStyle(.plain)
            .accessibilityAddTraits(open ? .isSelected : [])
            if open {
                TextField("Your answer", text: Binding(get: { draft.others[item.id] ?? "" }, set: { draft.others[item.id] = $0 }), axis: .vertical)
                    .lineLimit(1...4)
                    .focused(focused, equals: item.id)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .background(Color.surface2, in: .rect(cornerRadius: 14))
            }
        }
    }
}

struct OpenOfferChoice: View {
    let item: OpenItem
    @Binding var draft: OpenDraft
    var title: String?
    var detail: String?

    var body: some View {
        let selected = draft.offers.contains(item.id)
        Button {
            draft.toggleOffer(item)
        } label: {
            ChoiceRow(title: title ?? item.label, detail: detail ?? item.description, symbol: ChoiceRow.symbol(multi: true, selected: selected), selected: selected)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

extension Computer {
    /// How this computer gives a new pairing code.
    var pairingStep: String {
        word == "server" ? "on that server run clubmate server invite." : "on that Mac choose Clubmate › Pair iPhone or iPad."
    }
}

extension EnvironmentValues {
    /// What the text of a page calls its computer: "Mac" or "server".
    @Entry var computerWord = "computer"
}
