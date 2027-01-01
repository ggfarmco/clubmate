import SwiftUI

import CompanionKit

struct AskNode: View {
    let node: SDUINode
    let context: SDUIContext

    @State private var own = SDUIFormState()
    @Environment(\.askForm) private var shared
    @Environment(SDUISends.self) private var sends: SDUISends?

    var body: some View {
        if let form = node.askForm {
            let split = form.footSplit
            let state = shared ?? own
            VStack(alignment: .leading, spacing: 16) {
                FormNode(node: SDUINode(type: form.type, id: form.id, props: form.props, children: split.rest), context: context, shared: state)
                if shared == nil {
                    ActionRow(buttons: split.buttons, context: context, spread: false)
                        .environment(\.sduiForm, state)
                }
            }
            .environment(\.choiceTiles, true)
            .onChange(of: sends?.answered) { _, answered in
                if let id = node.id, answered?.first == id { state.clear() }
            }
        }
    }
}

struct AgentCardNode: View {
    @Environment(\.computerWord) private var computer
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.chatSeat) private var seat
    @Environment(CompanionModel.self) private var model
    @Environment(\.sduiInset) private var inset
    @State private var draft = ConnectDraft()
    @State private var fold = ReposFold()
    @State private var review = false
    @State private var later = false

    private var blocked: String? {
        if node.bool("disabled") == true { return node.string("reason") ?? "Unavailable" }
        if let seat, seat.screens.computer.line == nil { return "Connect to answer." }
        return nil
    }

    private func decode<T: Decodable>(_ type: T.Type) -> T? {
        guard let data = try? JSONEncoder().encode(node.props) else { return nil }
        return try? JSONDecoder().decode(T.self, from: data)
    }

    var body: some View {
        Group {
            if node.type == "request.connectRepo", let card = decode(ConnectCard.self) {
                ConnectRepoCard(card: card, blocked: blocked, draft: $draft, answer: { answers in
                    let picks = answers.map { JSONValue.object(["path": .string($0.path), "action": .string($0.action.rawValue)]) }
                    await context.fire(node, .named("connectAnswer", .object(["request": .string(card.request), "answers": .array(picks), "seen": .string(card.seen ?? "")])))
                })
            } else if node.type == "request.land", let card = decode(LandCard.self) {
                land(card)
            } else if node.type == "repos", let card = ReposCard(screenNode: node) {
                ReposCardView(card: card, fold: fold, blocked: blocked, toggleCard: { fold.toggle(card) },
                              toggleRow: { fold.toggle($0) }, run: { action, row in
                    press(row.actions, action.id)
                }, archive: { press(node.string("footerAction"), nil) })
            } else {
                other
            }
        }
        .padding(.horizontal, inset)
    }

    private func press(_ group: String?, _ action: String?) {
        guard let group, let button = node.children.first(where: { $0.id == group })?.children.first(where: {
            action == nil || $0.string("action") == action
        }), button.bool("disabled") != true else { return }
        context.run { await $0.fire(button, .click) }
    }

    private func answer(_ card: LandCard, _ option: String, tip: String? = nil) async {
        var fields: [String: JSONValue] = ["request": .string(card.request), "action": .string(option)]
        fields["tip"] = tip.map(JSONValue.string)
        await context.fire(node, .named("landAnswer", .object(fields)))
    }

    @ViewBuilder private func land(_ card: LandCard) -> some View {
        if card.choice {
            LandChoiceCard(card: card, blocked: blocked) { await answer(card, $0) }
        } else if let ref = seat?.drawn?.ref, let store = model.media(computer: ref.workspace.computer, workspace: ref.workspace.workspace) {
            LandDock(card: card, later: later, session: nil, blocked: blocked, review: { review = true },
                     openSession: { seat?.move?(.push(.session($0))) }, notNow: { later = $0 })
                .sheet(isPresented: $review) {
                    LandReviewSheet(card: card, store: store, blocked: blocked) { tip in
                        await answer(card, LandCard.merge, tip: tip)
                    }
                }
        }
    }

    @ViewBuilder private var other: some View {
        switch node.type {
        case "asideFold":
            DisclosureGroup(node.string("label") ?? "") {
                SDUIChildren(node: node, context: context)
            }
            if let value = node.string("value") { Text(value) }
            if let note = node.string("note") { Text(note).font(.footnote) }
        case "radio":
            Button {
                context.run { await $0.fire(node, .named(node.string("action") ?? "tap", node.props["value"] ?? .null)) }
            } label: {
                Label(node.string("label") ?? "", systemImage: node.bool("on") == true ? "largecircle.fill.circle" : "circle")
            }.disabled(node.bool("disabled") == true)
            SDUIChildren(node: node, context: context)
        case "crumb":
            HStack {
                Text(((node.props["parts"]?.arrayValue ?? []).compactMap(\.stringValue) + [node.string("leaf") ?? ""]).joined(separator: " › "))
                    .lineLimit(2)
                if let note = node.string("note") { Text(note) }
                SDUIChildren(node: node, context: context)
            }.font(.footnote)
        case "impact":
            VStack(alignment: .leading) {
                ForEach(Array((node.props["rows"]?.arrayValue ?? []).enumerated()), id: \.offset) { _, row in
                    HStack {
                        Text(row["title"]?.stringValue ?? "")
                        Spacer()
                        Text(row["count"]?.stringValue ?? "")
                    }
                }
                SDUIChildren(node: node, context: context)
            }
        case "sheet":
            Color.clear.frame(height: 0)
                .sheet(isPresented: .constant(true)) {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 16) {
                            Text(node.string("title") ?? "").font(.headline)
                            SDUIChildren(node: node, context: context)
                            if let cancel = node.string("cancel") {
                                Button("Cancel") { context.run { await $0.fire(node, .named(cancel, .null)) } }
                            }
                        }.padding()
                    }.interactiveDismissDisabled()
                }
        case "toolOffer" where !(node.string("quiet") ?? "").isEmpty:
            OfferedRow(offer: OfferEntry(label: node.string("quiet") ?? ""))
        default:
            VStack(alignment: .leading, spacing: 6) {
                ForEach(["header", "title", "text", "code", "lead", "detail", "word"], id: \.self) { key in
                    if let text = node.string(key) { Text(text).textSelection(.enabled) }
                }
                if node.type == "toolOffer", let label = node.string("button") {
                    Label(label + " · On the \(computer)", systemImage: "desktopcomputer").font(.footnote)
                }
                SDUIChildren(node: node, context: context)
            }
            .padding(12)
            .background(Color.surface1, in: .rect(cornerRadius: 16))
        }
    }
}
