import Foundation

import ClubmateProtocol

struct PendingAct {
    var id: String
    var node: String
    var source: String
    var object: String
    /// Made on this very screen, and not on another one that shows the same thing.
    var isOwn: Bool
    /// The mark that it carries: what the person saw of the object.
    var mark: String?
    var seen: String?
    var overlay: [String: [JSONValue]] = [:]
    var fields: [String: JSONValue] = [:]
    var frames: Int
    var answered = false
    var pressed: Date?
    /// The opening of the page in which it was pressed.
    var opening: Int?
    var queued: Bool
}

extension LiveScreen {
    private static let answerWait: Duration = .seconds(2)
    private static let followFor: TimeInterval = 3

    var isActing: Bool { pending.contains { !$0.queued } }

    func set(_ key: String, _ value: JSONValue) {
        if key.contains(DocumentEdit.separator) {
            // A saved edit takes the place of the typed one.
            let old = DocumentEdit.isTyped(key) ? key : DocumentEdit.typedKey(key)
            if let text = local.fields[old], value == .null || old != key { clear([old: text]) }
            if value == .null { return changed() }
        }
        if let holder = copy?.tree.holder(of: key) {
            type(key, value, on: holder)
        } else {
            guard LocalState.fits(value, copy?.tree.state?[key]) else { return }
            local.state[key] = value
        }
        changed()
    }

    func type(_ key: String, _ value: JSONValue, on holder: ScreenNode) {
        waitingSubmit = nil
        tell(nil, in: key)
        let group = holder.form ?? holder
        if holder.props["secure"]?.boolValue == true { local.hide(key) }
        local.type(key, value, over: ScreenField.value(key, on: holder), in: group.id, seen: local.bases[group.id]?.seen ?? seen(in: group))
        holder.touch()
    }

    func discard() {
        model.draftGeneration += 1
        problems = [:]
        clear(local.fields)
        changed()
    }

    private func seen(in group: ScreenNode) -> [String: String] {
        let scope = scope(group, nil)
        return ActionPlan.seen(in: group) { Expression($0)?.value(in: scope) ?? .null }
    }

    private func changed() {
        saveDraft()
        settleTree()
    }

    func send(_ press: ScreenPress) {
        guard let tree = copy?.tree else { return }
        // A header's Back chip is a property of the header, not a child button, so the header sends its action.
        let header = tree.nodes[press.node] == nil ? tree.nodes.values.first { $0.type == "header" && $0.props["back"]?["id"]?.stringValue == press.node } : nil
        if header != nil, press.action == "back", model.behaves.backLeaves { return effect(.pop) }
        guard let node = tree.nodes[press.node] ?? header else { return }
        // Return must activate the visible local row, including after a disclosure changed its ID.
        if node.type == "keys", press.value == .string("return"), let root = model.tree?.node(node.id) {
            func selection(_ row: SDUINode) -> ScreenPress? {
                if row.type == "list", row.bool("keyCursor") == true, let focus = row.string("focus"),
                   let id = row.id, let op = tree.nodes[id]?.fields["on"]?["select"]?["do"]?.stringValue,
                   op == "set" || op == "toggle" {
                    return ScreenPress(node: id, action: "select", item: focus, value: .string(focus))
                }
                for child in row.children {
                    if let press = selection(child) { return press }
                }
                return nil
            }
            if let local = selection(root) { return send(local) }
        }
        let picked = node.rowProp == nil ? nil : press.item ?? press.value?.stringValue
        if node.id == TreePart.tree, node.type == "tree", let picked {
            if let key = SDUITreeMore.key(picked), !key.hasPrefix("group:") { return grow(key) }
            // The core finds an action only on the screen that has the row.
            if !["select", "expand", "collapse"].contains(press.action), let part = supplier(of: picked) { return part.send(press) }
        }
        switch press.action {
        case "reposToggle", "reposShow", "reposRow", "reposKey":
            let card = switch press.action {
            case "reposShow": tree.nodes[String(node.id.dropLast("/pill".count))]
            case "reposKey": node.children.first
            default: Optional(node)
            }
            guard let card, card.type == "repos" else { return }
            var disclosure = RepoDisclosure(node: card, choices: local.folds[card.id] ?? [:])
            if let fix = disclosure.press(press) {
                return send(ScreenPress(node: fix.id, action: "repoFix"))
            }
            local.folds[card.id] = disclosure.choices
            card.touch()
            changed()
            if press.action == "reposShow", let keys = card.parent {
                effect(.scrollTo(keys.id))
                effect(.focus(keys.id))
            }
            return
        case "expand", "collapse":
            guard let row = picked ?? press.value?.stringValue else { break }
            local.folds[node.id, default: [:]][row] = press.action == "expand"
            if node.id == TreePart.tree, press.action == "collapse", let key = part(of: row) { partCounts[key] = nil }
            node.touch()
            changed()
        case "sort":
            local.sort[node.id] = press.value
            node.touch()
            changed()
        default: break
        }
        let declared = ActionPlan.action(for: press.action, on: node)
        if declared == nil, ["expand", "collapse", "sort", ScreenPress.appear].contains(press.action) { return }
        let row = picked.flatMap { ActionPlan.row($0, in: node) }
        if let entry = RowRules.entry(press, of: row, on: node) {
            return run(RowRules.event(entry, over: declared ?? node.fields["on"]?["menu"], of: RowRules.subject(row, on: node)), press, on: node, item: picked)
        }
        run(declared ?? .object(["do": .string("event")]), press, on: node, item: picked ?? (node.type == "tabs" ? press.value?.stringValue : nil))
    }

    func appear() {
        guard sub != nil || workspace.line == nil, let tree = copy?.tree else { return }
        for node in tree.nodes.values {
            guard let event = node.fields["on"]?[ScreenPress.appear], sub != nil || event["offline"]?.stringValue == "queue" else { continue }
            let scope = scope(node, nil)
            let value = ActionPlan.value(event, given: nil) { Expression($0)?.value(in: scope) ?? .null } ?? .null
            guard appeared[node.id] != value else { continue }
            appeared[node.id] = value
            send(ScreenPress(node: node.id, action: ScreenPress.appear))
        }
    }

    private func scope(_ node: ScreenNode, _ item: String?) -> ExpressionScope {
        var scope = ExpressionScope(state: local.values(copy?.tree.state), env: workspace.env, now: workspace.now())
        scope.fields = { [local, copy] id in local.fields[id] ?? copy?.tree.holder(of: id).flatMap { ScreenField.value(id, on: $0) } }
        scope.item = item.flatMap { ActionPlan.row($0, in: node)?.objectValue ?? RowRules.tab($0, in: node) } ?? [:]
        return scope
    }

    private func run(_ steps: ArraySlice<JSONValue>, _ press: ScreenPress, on node: ScreenNode, item: String?, then next: @escaping @MainActor @Sendable () -> Void) {
        guard let step = steps.first else { return next() }
        run(step, press, on: node, item: item) { [weak self] in self?.run(steps.dropFirst(), press, on: node, item: item, then: next) }
    }

    func presentedSheet(_ id: String) -> ScreenRef? {
        guard let node = copy?.tree.nodes[id], let action = ActionPlan.action(for: "tap", on: node),
              action["do"]?.stringValue == "present" else { return nil }
        let scope = scope(node, nil)
        return target(action) { Expression($0)?.value(in: scope) ?? .null }
    }

    private func target(_ action: JSONValue, _ eval: (JSONValue) -> JSONValue) -> ScreenRef? {
        guard let route = action["route"]?.stringValue else { return nil }
        return ref.to(route, ActionPlan.places(action["params"], eval).compactMapValues(Expression.text))
    }

    private func run(_ action: JSONValue, _ press: ScreenPress, on node: ScreenNode, item: String?, then next: @escaping @MainActor @Sendable () -> Void = {}) {
        if action["do"]?.stringValue == "seq" { return run((action["steps"]?.arrayValue ?? [])[...], press, on: node, item: item, then: next) }
        let scope = scope(node, item)
        let eval = { (ast: JSONValue) in Expression(ast)?.value(in: scope) ?? .null }
        func text(_ key: String) -> String? { action[key].flatMap { Expression.text(ActionPlan.place($0, eval)) } }
        if action["do"]?.stringValue != "event", action["offline"]?.stringValue == "refuse", workspace.line == nil {
            return effect(.refused(press, .offline(action: node.props["label"]?.stringValue ?? Self.verb(press.action), cant: text("cant").flatMap { $0.isEmpty ? nil : $0 })))
        }
        switch action["do"]?.stringValue {
        case "event": return ask(action, press, on: node, item: item, eval, then: next)
        case "set":
            guard let key = action["state"]?.stringValue, let value = action["value"].map({ ActionPlan.place($0, eval) }), LocalState.fits(value, copy?.tree.state?[key]) else { break }
            local.state[key] = value
            changed()
        case "toggle":
            guard let key = action["state"]?.stringValue, let on = scope.state[key]?.boolValue else { break }
            local.state[key] = .bool(!on)
            changed()
        case "push": target(action, eval).map { effect(.push($0, title: text("title"))) }
        case "replace": target(action, eval).map { effect(.replace($0, title: text("title"))) }
        case "present": target(action, eval).map { effect(.present($0, title: text("title"))) }
        case "pop": effect(.pop)
        case "dismiss": effect(.dismiss)
        case "copy": text("value").map { effect(.copy($0)) }
        case "openUrl": text("value").map { effect(.openURL($0)) }
        case "share": text("value").map { effect(.share($0)) }
        case "focus": text("target").map { effect(.focus($0)) }
        case "scrollTo": text("target").map { effect(.scrollTo($0)) }
        case "native": action["kind"]?.stringValue.map { effect(.native(NativeCall(kind: $0, press: press, then: action["then"]))) }
        default: break
        }
        next()
    }

    func finish(_ call: NativeCall, _ value: JSONValue?) {
        guard let then = call.then, let node = copy?.tree.nodes[call.press.node] else { return }
        var press = call.press
        press.value = value ?? press.value
        run(then, press, on: node, item: node.rowProp == nil ? nil : press.item ?? call.press.value?.stringValue)
    }

    /// What the queue calls an action that has no title. A person never sees the name of an action.
    private static func thing(_ action: String) -> String {
        switch action {
        case "send": "Message"
        case "comment": "Comment"
        case "note": "Note"
        case "post": "Post"
        default: "Action"
        }
    }

    /// The same for "Can't …", where the button has no label.
    private static func verb(_ action: String) -> String { action == "elicitationPick" ? "Send answers" : "Do this" }

    private func effect(_ effect: ScreenEffect) {
        // The views know only the list, not its parts.
        workspace.onEffect((base ?? self).model, effect)
    }

    private func ask(_ event: JSONValue, _ press: ScreenPress, on node: ScreenNode, item: String?, _ eval: @escaping (JSONValue) -> JSONValue, then next: @escaping @MainActor @Sendable () -> Void) {
        let words = { (key: String) in event[key].map { ActionPlan.place($0, eval) }?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        let name = event["action"]?.stringValue ?? press.action
        let title = words("title") ?? Self.thing(name)
        let verb = words("title") ?? Self.verb(name)
        let cant = words("cant")
        var value = ActionPlan.value(event, given: press.value, eval)
        let source = "\(node.id)/\(name)"
        let row = item ?? copy?.tree.row(of: node)?.row.id ?? press.item
        let object = words("target") ?? "\(ref.address)/\(row ?? node.id)"
        if let seen = local.seen(by: source, of: submitted(node, value)) ?? pending.last(where: { $0.answered && $0.source == source })?.seen ?? ownMark(of: object, over: value?["seen"]?.stringValue) { value = value?.seeing(seen) }
        let defs = copy?.tree.state
        let act = ScreenAct(
            workspace: ref.workspace.workspace, route: ref.route, params: ref.params, node: node.id, action: name,
            item: row, value: value, state: defs == nil ? nil : .object(local.values(defs)),
            seen: value?["seen"]?.stringValue, requestId: "rq_" + UUID().uuidString.lowercased()
        )
        let overlay = ActionPlan.overlay(event, eval)
        let read = event["offline"]?.stringValue == "read"
        let isQueued = read || event["offline"]?.stringValue == "queue"
        let admitted = isQueued ? nil : try? workspace.line?.admission(for: ref.workspace)
        let go: @MainActor @Sendable () -> Void = { [weak self] in
            guard let self else { return }
            if !isQueued, admitted == nil { return effect(.refused(press, .offline(action: verb, cant: cant))) }
            let isQuiet = read || isQueued && press.action == ScreenPress.appear
            if !isQuiet {
                add(act, of: object, overlay, queued: isQueued, pressed: workspace.now())
            }
            if isQuiet {
                let entry = QueuedAction(act: act, computer: ref.workspace.computer, object: object, title: title, at: workspace.now(), quiet: true)
                Task { [workspace] in
                    guard !workspace.isEnded else { return }
                    try? await workspace.queue.enqueue(entry)
                }
            } else if isQueued {
                Task { await self.enqueue(act, press, object, title, cant) }
            } else if let admitted {
                saving = Task { [saving] in
                    if act.seen != nil || node.type == "document" { await saving?.value }
                    await self.act(act, press, verb, cant, admitted)
                }
            }
            next()
        }
        if let text = words("confirm"), !Materialiser.asks(node.type) {
            effect(.confirm(ScreenQuestion(text: text, action: words("title") ?? node.props["label"]?.stringValue ?? "Continue", press: press, yes: go)))
        } else {
            go()
        }
    }

    private func add(_ act: ScreenAct, of object: String, _ overlay: [String: [JSONValue]], queued: Bool, pressed: Date?) {
        let isOwn = isOwn(act)
        let node = isOwn ? copy?.tree.nodes[act.node] : nil
        // The queue already took these fields. A replay must not claim the next draft.
        let sheet = queued && node?.form?.cancels == true
        let fields = node.flatMap { node in
            pressed == nil && (sheet || ["composer", "document"].contains(node.type)) ? nil : submitted(node, act.value)
        } ?? [:]
        let new = PendingAct(
            id: act.requestId, node: isOwn ? act.node : "", source: isOwn ? act.source : "", object: object, isOwn: isOwn, mark: act.seen, overlay: overlay, fields: fields,
            frames: frames, pressed: pressed, opening: pressed == nil ? nil : opening, queued: queued
        )
        // A field that keeps its text to itself until it is sent can stand over a text that was refused before.
        if queued, pressed != nil {
            for (id, value) in fields where local.fields[id] != nil { local.fields[id] = value }
            if sheet { waitingSubmit = workspace.line == nil ? nil : act.requestId }
        }
        pending.append(new)
        touch(new)
        if isOwn {
            tell(nil, in: act.node)
            if let form = node?.form, form.isFramed { ([form.id] + ScreenField.ids(in: form)).forEach { tell(nil, in: $0) } }
        }
        if fields.isEmpty { draw() } else { settleTree() }
    }

    private func tell(_ problem: String?, in node: String) {
        guard problems[node] != problem else { return }
        problems[node] = problem
        copy?.tree.nodes[node]?.touch()
    }

    /// Where a form says why it was refused. A framed form also answers for its other buttons, and at the field that the code names.
    private func place(of press: ScreenPress, _ code: String?) -> String? {
        guard let node = copy?.tree.nodes[press.node], let form = node.form, !form.asksApart, form.props["autosave"]?.boolValue != true else { return nil }
        guard form.isFramed else { return node.id == form.id ? form.id : nil }
        guard let code, ScreenField.ids(in: form).contains(code), model.tree?.node(code) != nil else { return form.id }
        return code
    }

    private func submitted(_ node: ScreenNode, _ value: JSONValue?) -> [String: JSONValue] {
        if node.type == "document" {
            // A single choice and None of these both replace Other. Multi picks can coexist with it.
            // Capture the old draft now so a newer edit survives a delayed reply.
            if let raw = value?.stringValue, let event = try? JSONDecoder().decode(JSONValue.self, from: Data(raw.utf8)),
               let q = event["q"]?.stringValue, let op = event["op"]?.stringValue, op == "pick" || op == "none",
               let state = node.props["ask"]?.stringValue,
               let body = try? JSONDecoder().decode(JSONValue.self, from: Data(state.utf8)),
               let question = body["questions"]?.arrayValue?.first(where: { $0["id"]?.stringValue == q }),
               question["kind"]?.stringValue == (op == "none" ? "multi" : "single") {
                return answers(node.id).filter {
                    let draft = DocumentEdit(node.id, $0.value.stringValue)?.event
                    return draft?["op"]?.stringValue == "other" && draft?["q"]?.stringValue == q
                }
            }
            guard let edit = DocumentEdit(node.id, value?.stringValue), let value, local.fields[edit.key] == value else { return [:] }
            return [edit.key: value]
        }
        // Stop, a model change and attaching an editor selection must leave the draft alone.
        if node.type == "composer" {
            guard let text = value?["text"]?.stringValue,
                  (local.fields[node.id]?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines) == text.trimmingCharacters(in: .whitespacesAndNewlines)
            else { return [:] }
            var submitted: [String: JSONValue] = [:]
            submitted[node.id] = local.fields[node.id]
            let start = ScreenModel.composerStart(node.id)
            if value?["session"] != nil { submitted[start] = local.fields[start] }
            let key = ScreenModel.composerFiles(node.id)
            if let files = local.fields[key], value?["attachments"] != nil {
                submitted[key] = files
            }
            return submitted
        }
        if let form = node.form, let values = value?.objectValue {
            let ids = ScreenField.ids(in: form)
            return values.filter { ids.contains($0.key) }
        }
        return Dictionary(uniqueKeysWithValues: ScreenField.ids(of: node).compactMap { id in local.fields[id].map { (id, $0) } })
    }

    private func isOwn(_ act: ScreenAct) -> Bool {
        act.route == ref.route && (act.params ?? [:]) == ref.params
    }

    private func touch(_ act: PendingAct) {
        for id in act.overlay.keys { copy?.tree.nodes[id]?.touch() }
    }

    private func answers(_ node: String) -> [String: JSONValue] {
        local.fields.filter { key, value in
            guard key.hasPrefix(DocumentEdit.prefix(node)),
                  let edit = DocumentEdit(node, value.stringValue), edit.key == key else { return false }
            return ["other", "text"].contains(edit.event["op"]?.stringValue)
        }
    }

    /// A confirmation, an earlier edit or a disk flush can outlive its line.
    func deliver(_ act: ScreenAct, under admitted: WorkspaceAdmission) async throws -> ScreenActed {
        guard let line = workspace.line, !workspace.isEnded,
              (try? line.admission(for: ref.workspace)) == admitted else { throw ChannelError.notSent }
        let answer: ScreenActed = try await line.call("ui.act", act)
        guard workspace.line === line, !workspace.isEnded, line.keeps(ref.workspace) else { throw ChannelError.lost }
        return answer
    }

    // The preview can contain answers saved while offline. The final operation
    // uses the server copy, so first commit those edits in order.
    private func commitAnswers(_ edits: [String: JSONValue], for act: ScreenAct, under admitted: WorkspaceAdmission) async throws -> ScreenActed? {
        for key in edits.keys.sorted() {
            guard answers(act.node) == edits else { break }
            var edit = act
            edit.requestId = "rq_" + UUID().uuidString.lowercased()
            edit.value = edits[key]
            let answer = try await deliver(edit, under: admitted)
            if !answer.ok { return answer }
        }
        guard answers(act.node) == edits else { throw CancellationError() }
        return nil
    }

    private func act(_ act: ScreenAct, _ press: ScreenPress, _ title: String, _ cant: String?, _ admitted: WorkspaceAdmission) async {
        var act = act
        let fields = pending.first { $0.id == act.requestId }?.fields ?? [:]
        if act.seen != nil, let seen = local.seen(by: act.source, of: fields) ?? pending.first(where: { $0.id == act.requestId })?.mark { (act.seen, act.value) = (seen, act.value?.seeing(seen)) }
        do {
            let document = act.action == "ask" && copy?.tree.nodes[act.node]?.type == "document"
            let event = document ? act.value?.stringValue.flatMap { try? JSONDecoder().decode(JSONValue.self, from: Data($0.utf8)) } : nil
            let final = event?["op"]?.stringValue == "send"
            let edits = final ? answers(act.node) : fields
            if final, let failure = try await commitAnswers(edits, for: act, under: admitted) {
                return refuse(act.requestId, press, .said(code: failure.code, message: failure.message ?? ""))
            }
            let answer = try await deliver(act, under: admitted)
            guard answer.ok else {
                if answer.code == "stale" { changedSince(act, fields, answer) }
                return refuse(act.requestId, press, .said(code: answer.code, message: answer.message ?? ""))
            }
            if document {
                // Do not resend an already acknowledged edit while waiting for the frame.
                clear(edits)
                if !edits.isEmpty { changed() }
            }
            landed(act.requestId, answer)
            effect(.acted(press, answer))
        } catch {
            refuse(act.requestId, press, ScreenRefusal(error, action: title, cant: cant))
        }
    }

    private func changedSince(_ act: ScreenAct, _ fields: [String: JSONValue], _ answer: ScreenActed) {
        if let seen = answer.seen {
            local.rebase((answer.current?.objectValue ?? [:]).filter { fields[$0.key] != nil }, action: act.source, seen: seen)
        } else {
            for (id, base) in local.bases where base.fields.keys.contains(where: { fields[$0] != nil }) {
                guard let tree = copy?.tree, let group = tree.nodes[id] else { continue }
                for field in base.fields.keys {
                    guard let value = tree.holder(of: field).flatMap({ ScreenField.value(field, on: $0) }) else { continue }
                    local.rebase([field: value], action: act.source, seen: nil)
                }
                local.rebase(id, seen: seen(in: group))
            }
        }
        saveDraft()
    }

    private func refuse(_ id: String, _ press: ScreenPress, _ refusal: ScreenRefusal) {
        if case .said(let code, let message) = refusal, !message.isEmpty, let place = place(of: press, code) {
            tell(message, in: place)
            drop { $0.id == id }
            effect(.inlineRefused(press))
            if copy?.tree.nodes[place]?.type != "form" { effect(.focus(place)) }
            return
        }
        drop { $0.id == id }
        effect(.refused(press, refusal))
    }

    private func enqueue(_ act: ScreenAct, _ press: ScreenPress, _ object: String, _ title: String, _ cant: String?) async {
        let node = copy?.tree.nodes[act.node]
        guard !workspace.isEnded else { return refuse(act.requestId, press, .notStored) }
        let mine = pending.first { $0.id == act.requestId }
        let fields = mine?.fields ?? [:]
        let edit = node?.type == "document" ? DocumentEdit(act.node, act.value?.stringValue) : nil
        let text = edit?.text ?? act.value?.stringValue ?? words(fields)
        let before = local
        var left = local
        let leaves = edit != nil || ["form", "button", "composer"].contains(node?.type) && node?.form?.props["autosave"]?.boolValue != true
        if leaves { left.clear(fields) }
        let draft = local.draft.map { ActionDraft(ref: ref, value: $0, left: left.draft) }
        let action = QueuedAction(
            act: act, computer: ref.workspace.computer, object: object, title: title, at: workspace.now(),
            text: text.isEmpty ? nil : text, check: copy?.tree.meta?["title"]?.stringValue, draft: draft
        )
        do {
            try await workspace.queue.enqueue(action)
        } catch {
            for (id, value) in fields where [nil, .string("")].contains(local.fields[id]) && copy?.tree.holder(of: id).map({ ScreenField.value(id, on: $0) != value }) == true { set(id, value) }
            switch error as? OutboxError {
            case .refused(let answer):
                if answer.code == "stale" { changedSince(act, fields, answer) }
                return refuse(act.requestId, press, .said(code: answer.code, message: AccessWords.refused("this action", answer.message ?? "")))
            case .notKept(mayHaveRun: true): return refuse(act.requestId, press, .mayHaveRun(action: title, cant: cant))
            default: return refuse(act.requestId, press, .notStored)
            }
        }
        let typed = local != before
        if leaves { clear(fields) }
        // Once the queue owns the text, even an identical title is a new draft.
        if leaves, let index = pending.firstIndex(where: { $0.id == act.requestId }) {
            pending[index].fields = [:]
        }
        if typed { saveDraft() }
        settleTree()
        guard mine?.opening == opening else { return }
        if workspace.line == nil { return leave(node) }
        if model.behaves.layout == .start, uses > 0, pending.contains(where: { $0.id == act.requestId && !$0.answered }) { effect(.starting(action)) }
    }

    /// What the person wrote in these fields, in the order of the page.
    private func words(_ fields: [String: JSONValue]) -> String {
        var lines: [String] = []
        copy?.tree.root?.forEach { node in
            guard ["textField", "header", "choice", "composer"].contains(node.type) else { return }
            for id in ScreenField.ids(of: node) where node.type != "choice" || id != node.id {
                if let text = fields[id]?.stringValue, !text.isEmpty, ScreenField.value(id, on: node) != fields[id] { lines.append(text) }
            }
        }
        return lines.joined(separator: "\n")
    }

    private func leave(_ node: ScreenNode?) {
        guard uses > 0, node?.form?.cancels == true, local.fields.isEmpty else { return }
        effect(.pop)
    }

    func reportDraftReturned(_ act: ScreenAct, _ answer: ScreenActed) async {
        let source = pending.first { $0.id == act.requestId }?.opening
        await undone(act.requestId)
        guard uses > 0, source == opening, let target = answer.nav?.replace else { return }
        let destination = ref.to(target.route, target.params)
        let press = ScreenPress(node: act.node, action: "submit", value: act.value)
        effect(.confirm(ScreenQuestion(
            text: "This report already has a session. Your message and attachments were not sent. They are saved in the report draft.",
            action: "Open Session", press: press, yes: { [weak self] in
                self?.effect(.replace(destination, title: nil))
            }, destructive: false)))
    }

    func settled(_ id: String, _ answer: ScreenActed) {
        guard pending.contains(where: { $0.id == id }) else { return }
        guard answer.ok else { return end { $0.id == id } }
        landed(id, answer)
    }

    private func landed(_ id: String, _ answer: ScreenActed) {
        var follows = false, isSameOpening = false
        let late = pending.first { $0.id == id }.flatMap { copy?.tree.nodes[$0.node] }
        if let at = pending.firstIndex(where: { $0.id == id }) {
            isSameOpening = uses > 0 && pending[at].opening == opening
            if pending[at].queued, late?.form?.cancels == true {
                // A slow first delivery still belongs to the waiting sheet.
                // A replay or a superseded submission must not even pop it.
                isSameOpening = isSameOpening && waitingSubmit == id
                follows = isSameOpening
                if waitingSubmit == id { waitingSubmit = nil }
            } else {
                follows = isSameOpening && pending[at].pressed.map { workspace.now().timeIntervalSince($0) <= Self.followFor } ?? false
            }
            (pending[at].answered, pending[at].seen) = (true, answer.seen)
            passMark(from: pending[at])
            local.rebase(pending[at].fields, action: pending[at].source, seen: answer.seen)
            if pending[at].frames < frames {
                dropAnswered()
                settleTree()
            } else {
                Task {
                    try? await Task.sleep(for: Self.answerWait)
                    guard pending.contains(where: { $0.id == id }) else { return }
                    dropAnswered { $0.id == id }
                    settleTree()
                }
            }
        }
        guard let nav = answer.nav else { return }
        guard follows else { return isSameOpening ? leave(late) : () }
        if let to = nav.push { effect(.push(ref.to(to.route, to.params), title: nil)) }
        if let to = nav.replace { effect(.replace(ref.to(to.route, to.params), title: nil)) }
        if nav.pop == true { effect(.pop) }
    }

    /// The person's own answered action changed the object, so what they pressed over the same mark goes over the new one.
    /// A change of another person is in no answer, so its refusal stays.
    private func passMark(from done: PendingAct) {
        guard let mark = done.mark, let seen = done.seen else { return }
        for i in pending.indices where !pending[i].answered && !pending[i].queued && pending[i].object == done.object && pending[i].mark == mark {
            pending[i].mark = seen
        }
    }

    private func ownMark(of object: String, over mark: String?) -> String? {
        guard var mark else { return nil }
        let given = mark
        for done in pending where done.answered && done.object == object && done.mark == mark {
            if let seen = done.seen { mark = seen }
        }
        return mark == given ? nil : mark
    }

    func undone(_ id: String) async {
        guard pending.first(where: { $0.id == id })?.isOwn != false else { return drop { $0.id == id } }
        let draft = try? await workspace.storage.draft(ref)
        if let draft { local = LocalState(draft: draft) }
        copy?.tree.root?.forEach { $0.drawn = nil }
        drop { $0.id == id }
        settleTree()
    }

    func dropAnswered(where fits: (PendingAct) -> Bool = { _ in true }) {
        let done = pending.filter { $0.answered && fits($0) }
        guard !done.isEmpty else { return }
        for act in done {
            clear(act.fields)
            if act.fields.allSatisfy({ id, sent in copy?.tree.holder(of: id).map { ScreenField.value(id, on: $0) == sent } ?? false }) {
                for (id, base) in local.bases where base.fields.keys.contains(where: { act.fields[$0] != nil }) {
                    local.rebase(id, seen: copy?.tree.nodes[id].map(seen(in:)) ?? [:])
                }
            }
            local.rebase(act.fields, action: act.source, seen: act.seen)
            touch(act)
        }
        let ids = Set(done.map(\.id))
        pending.removeAll { ids.contains($0.id) }
        saveDraft()
        workspace.release(self)
    }

    private func clear(_ fields: [String: JSONValue]) {
        for (id, value) in fields where local.fields[id] == value { copy?.tree.holder(of: id)?.touch() }
        local.clear(fields)
    }

    private func drop(where gone: (PendingAct) -> Bool) {
        for act in pending where gone(act) { touch(act) }
        let fields = pending.filter(gone).reduce(into: [:]) { $0.merge($1.fields) { $1 } }
        pending.removeAll(where: gone)
        dropPicks { fields[$0] != nil }
        settleTree()
        workspace.release(self)
    }

    /// The row of the queue holds the text of an action that ended without a result. The page shows what the thing has.
    private func end(where gone: (PendingAct) -> Bool) {
        for act in pending where gone(act) { clear(act.fields) }
        saveDraft()
        drop(where: gone)
    }

    func queued(_ entries: [QueuedAction]) {
        guard loaded else { return }
        defer { draw() }
        let open: Set<QueuedAction.State> = [.waiting, .sending, .retrying]
        if let waitingSubmit, entries.contains(where: { $0.id == waitingSubmit && ($0.unanswered || $0.state == .retrying) }) {
            self.waitingSubmit = nil
        }
        let ended = Set(entries.filter { !open.contains($0.state) }.map(\.id))
        if pending.contains(where: { ended.contains($0.id) }) { end { ended.contains($0.id) } }
        if workspace.knowsQueue, !knowsPicks {
            for entry in entries where ended.contains(entry.id) && isOwn(entry.act) { clear(entry.act.value?.objectValue ?? [:]) }
        }
        for entry in entries where open.contains(entry.state) && entry.act.workspace == ref.workspace.workspace {
            guard isOwn(entry.act), !pending.contains(where: { $0.id == entry.id }) else { continue }
            var overlay: [String: [JSONValue]] = [:]
            if let node = copy?.tree.nodes[entry.act.node], let event = ActionPlan.event(entry.act.action, on: node) {
                var scope = scope(node, entry.act.item)
                scope.state = entry.act.state?.objectValue ?? scope.state
                let values = entry.act.value?.objectValue ?? [:]
                let fields = scope.fields
                scope.fields = { values[$0] ?? fields($0) }
                overlay = ActionPlan.overlay(event) { [scope] in Expression($0)?.value(in: scope) ?? .null }
            }
            add(entry.act, of: entry.object, overlay, queued: true, pressed: nil)
        }
        guard workspace.knowsQueue, !knowsPicks else { return }
        knowsPicks = true
        dropPicks { _ in true }
    }

    private func dropPicks(where fits: (String) -> Bool) {
        let sent = Set(pending.flatMap(\.fields.keys))
        let picks = local.fields.filter { id, _ in
            fits(id) && !sent.contains(id) && copy?.tree.holder(of: id).map(ScreenField.answersAtOnce) == true
        }
        guard !picks.isEmpty else { return }
        clear(picks)
        saveDraft()
        settleTree()
    }
}

extension ScreenTree {
    func holder(of field: String) -> ScreenNode? {
        if let node = nodes[field], ScreenField.ids(of: node).contains(field) { return node }
        if let split = field.range(of: DocumentEdit.separator), let node = nodes[String(field[..<split.lowerBound])],
           node.type == "document", node.props["ask"] != nil { return node }
        return nodes.values.first { ScreenField.ids(of: $0).contains(field) }
    }
}

extension JSONValue {
    func seeing(_ seen: String) -> JSONValue {
        guard case .object(var fields) = self else { return self }
        fields["seen"] = .string(seen)
        return .object(fields)
    }
}
