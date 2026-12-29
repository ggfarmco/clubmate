import Foundation

import ClubmateProtocol

/// A text or a pick that the server gives back to the person: a rewound message, a withdrawn answer.
struct Returned: Equatable {
    static let took = "took"

    var id: String
    var device: String
    var field: String
    var text: String?
    var value: JSONValue?

    init?(_ json: JSONValue, on node: String) {
        guard let id = json["id"]?.stringValue, !id.isEmpty else { return nil }
        (self.id, device, field) = (id, json["device"]?.stringValue ?? "", json["field"]?.stringValue ?? node)
        (text, value) = (json["text"]?.stringValue, json["value"])
    }

    /// What the field holds after this came back to it. A text goes under what is there, a pick never replaces a newer one.
    func put(in typed: JSONValue?, over shown: JSONValue?) -> JSONValue? {
        guard let text else { return typed == nil ? value : nil }
        let old = (typed ?? shown)?.stringValue ?? ""
        return .string(old.isEmpty ? text : old + "\n" + text)
    }
}

extension LiveScreen {
    /// The server keeps the text until this device says that it has it, so the text is on the disk here first.
    func takeReturned() {
        guard presence, uses > 0, sub != nil, let line = workspace.line, let tree = copy?.tree else { return }
        guard let admitted = try? line.admission(for: ref.workspace) else { return }
        let me = line.signedIn.subject.device
        var offered: Set<String> = [], have: [(node: String, id: String)] = [], isNew = false
        for node in tree.nodes.values where node.type == "composer" || node.type == "form" {
            for item in (node.props["returned"]?.arrayValue ?? []).compactMap({ Returned($0, on: node.id) }) {
                offered.insert(item.id)
                if !local.taken.contains(item.id) {
                    guard item.device.isEmpty || item.device == me, let holder = tree.holder(of: item.field) else { continue }
                    let shown = ScreenField.value(item.field, on: holder)
                    if let value = item.put(in: local.fields[item.field], over: shown) { type(item.field, value, on: holder) }
                    local.taken.insert(item.id)
                    isNew = true
                }
                if told.insert(item.id).inserted { have.append((node.id, item.id)) }
            }
        }
        let known = local.taken.count
        local.taken.formIntersection(offered)
        if isNew || local.taken.count != known { saveDraft() }
        guard !have.isEmpty else { return }
        Task {
            do {
                try await workspace.storage.flush()
                for (node, id) in have {
                    let act = ScreenAct(
                        workspace: ref.workspace.workspace, route: ref.route, params: ref.params, node: node, action: Returned.took,
                        value: .object(["id": .string(id)]), requestId: "rq_" + UUID().uuidString.lowercased()
                    )
                    _ = try await deliver(act, under: admitted)
                }
            } catch {
                for item in have { told.remove(item.id) }
            }
        }
    }
}
