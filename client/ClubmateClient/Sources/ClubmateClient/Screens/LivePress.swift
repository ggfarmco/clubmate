import Foundation

import ClubmateProtocol

struct PendingAct {
    var id: String
    var node: String
    var source: String
    var object: String
    /// Made on this very screen, and not on another one that shows the same thing.
    var isOwn: Bool
    var seen: String?
    var overlay: [String: [JSONValue]] = [:]
    var fields: [String: JSONValue] = [:]
    var changes: [ActionChange] = []
    var edits = false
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
        if let holder = copy?.tree.holder(of: key) {
            let group = holder.form ?? holder
            local.type(key, value, over: ScreenField.value(key, on: holder), in: group.id, seen: local.bases[group.id]?.seen ?? seen(in: group))
            holder.touch()
        } else {
            guard LocalState.fits(value, copy?.tree.state?[key]) else { return }
            local.state[key] = value
        }
        changed()
    }

    func discard() {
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
        guard let tree = copy?.tree, let node = tree.nodes[press.node] else { return }
        let picked = node.rowProp == nil ? nil : press.item ?? press.value?.stringValue
        switch press.action {
        case "expand", "collapse":
            guard let row = picked ?? press.value?.stringValue else { break }
            local.folds[node.id, default: [:]][row] = press.action == "expand"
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

    private func run(_ action: JSONValue, _ press: ScreenPress, on node: ScreenNode, item: String?, then next: @escaping @MainActor @Sendable () -> Void = {}) {
        if action["do"]?.stringValue == "seq" { return run((action["steps"]?.arrayValue ?? [])[...], press, on: node, item: item, then: next) }
        let scope = scope(node, item)
        let eval = { (ast: JSONValue) in Expression(ast)?.value(in: scope) ?? .null }
        func text(_ key: String) -> String? { action[key].flatMap { Expression.text(ActionPlan.place($0, eval)) } }
        func target() -> ScreenRef? {
            guard let route = action["route"]?.stringValue else { return nil }
            return ref.to(route, ActionPlan.places(action["params"], eval).compactMapValues(Expression.text))
        }
        if action["do"]?.stringValue != "event", action["offline"]?.stringValue == "refuse", workspace.line == nil {
            return effect(.refused(press, .offline(action: node.props["label"]?.stringValue ?? press.action)))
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
        case "push": target().map { effect(.push($0, title: text("title"))) }
        case "replace": target().map { effect(.replace($0, title: text("title"))) }
        case "present": target().map { effect(.present($0, title: text("title"))) }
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

    private func effect(_ effect: ScreenEffect) {
        workspace.onEffect(model, effect)
    }

    private func ask(_ event: JSONValue, _ press: ScreenPress, on node: ScreenNode, item: String?, _ eval: @escaping (JSONValue) -> JSONValue, then next: @escaping @MainActor @Sendable () -> Void) {
        let words = { (key: String) in event[key].map { ActionPlan.place($0, eval) }?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        let name = event["action"]?.stringValue ?? press.action
        let title = words("title") ?? name
        var value = ActionPlan.value(event, given: press.value, eval)
        let source = "\(node.id)/\(name)"
        if let seen = local.seen(by: source, of: submitted(node, value)) ?? pending.last(where: { $0.answered && $0.source == source })?.seen { value = value?.seeing(seen) }
        let defs = copy?.tree.state
        let act = ScreenAct(
            workspace: ref.workspace.workspace, route: ref.route, params: ref.params, node: node.id, action: name,
            item: item ?? copy?.tree.row(of: node)?.row.id ?? press.item, value: value, state: defs == nil ? nil : .object(local.values(defs)),
            seen: value?["seen"]?.stringValue, requestId: "rq_" + UUID().uuidString.lowercased()
        )
        let overlay = ActionPlan.overlay(event, eval)
        let object = words("target") ?? "\(ref.address)/\(act.item ?? act.node)"
        let isQueued = event["offline"]?.stringValue == "queue"
        let go: @MainActor @Sendable () -> Void = { [weak self] in
            guard let self else { return }
            if !isQueued, workspace.line == nil { return effect(.refused(press, .offline(action: title))) }
            let isQuiet = isQueued && press.action == ScreenPress.appear
            if !isQuiet {
                let pick = isQueued ? event["change"] : nil
                add(act, of: object, overlay, changes: pick.map { [ActionChange($0, over: self.present($0, of: object, item))].compactMap(\.self) }, queued: isQueued, pressed: workspace.now())
            }
            if isQuiet {
                let entry = QueuedAction(act: act, computer: ref.workspace.computer, object: object, title: title, at: workspace.now(), quiet: true)
                Task { [workspace] in try? await workspace.queue.enqueue(entry) }
            } else if isQueued {
                let sent = onlyChanges(act)
                Task { await self.enqueue(sent, press, object, title) }
            } else {
                saving = Task { [saving] in
                    if act.seen != nil { await saving?.value }
                    await self.act(act, press, title)
                }
            }
            next()
        }
        if let text = words("confirm"), !Materialiser.asks(node.type) {
            effect(.confirm(ScreenQuestion(text: text, action: title, press: press, yes: go)))
        } else {
            go()
        }
    }

    /// The value of a field that the person sees at this moment, in the row that they pressed or on the page.
    private func present(_ pick: JSONValue, of object: String, _ item: String?) -> JSONValue? {
        guard let field = pick["field"]?.stringValue else { return nil }
        guard let row = item.flatMap({ item in copy?.tree.nodes.values.lazy.filter { $0.type == "tree" }.compactMap { ActionPlan.row(item, in: $0) }.first { $0["activity"]?.stringValue == object } }) else {
            return waited[field] ?? copy?.tree.holder(of: field).flatMap { ScreenField.value(field, on: $0) }
        }
        return WaitingEdits.fold(waitingEdits.changes[object] ?? [], over: WaitingEdits.fields(of: row)) { _ in nil }[field]
    }

    private func add(_ act: ScreenAct, of object: String, _ overlay: [String: [JSONValue]], changes: [ActionChange]? = nil, queued: Bool, pressed: Date?) {
        let isOwn = act.route == ref.route && (act.params ?? [:]) == ref.params
        let node = isOwn ? copy?.tree.nodes[act.node] : nil
        let fields = node.map { submitted($0, act.value) } ?? [:]
        let edits = act.seen != nil && node?.form?.props["needsAny"] == nil
        let new = PendingAct(
            id: act.requestId, node: isOwn ? act.node : "", source: isOwn ? act.source : "", object: object, isOwn: isOwn, overlay: overlay, fields: fields, changes: changes ?? (queued ? self.changes(fields, over: edits ? waited : [:]) : []),
            edits: edits, frames: frames, pressed: pressed, opening: pressed == nil ? nil : opening, queued: queued
        )
        // A field that keeps its text to itself until it is sent can stand over a text that was refused before.
        if queued, pressed != nil {
            for (id, value) in fields where local.fields[id] != nil { local.fields[id] = value }
        }
        pending.append(new)
        touch(new)
        if isOwn { tell(nil, in: act.node) }
        new.changes.isEmpty ? draw() : settleTree()
    }

    /// The fields that differ from what the person saw: a form sends all its fields.
    private func changes(_ fields: [String: JSONValue], over waited: [String: JSONValue]) -> [ActionChange] {
        fields.sorted { $0.key < $1.key }.compactMap { id, mine in
            guard let field = copy?.tree.holder(of: id), let base = waited[id] ?? local.base(of: id) ?? ScreenField.value(id, on: field), mine != base else { return nil }
            return ActionChange(field: id, label: field.props["label"]?.stringValue ?? field.props["placeholder"]?.stringValue ?? id, base: base, mine: mine, names: ScreenField.names(of: field))
        }
    }

    /// The values that the queued edits give, in their order. An edit made over another value than the present one does not hide it.
    /// A form that makes a thing or asks a question holds no value of the object: it has no `seen`, or it needs an answer.
    var waited: [String: JSONValue] { fold(pending) }

    private func fold(_ acts: [PendingAct]) -> [String: JSONValue] {
        let changes = acts.filter(\.edits).flatMap { act in act.isOwn ? act.changes : act.changes.filter { holds($0.field, of: act.object) } }
        return WaitingEdits.fold(changes) { [copy] field in copy?.tree.holder(of: field).flatMap { ScreenField.value(field, on: $0) } }
    }

    /// An edit made on another screen of the same thing goes over the fields of the thing here, and not over a form that asks something.
    private func holds(_ field: String, of object: String) -> Bool {
        guard let holder = copy?.tree.holder(of: field), holder.form?.props["needsAny"] == nil else { return false }
        return WaitingEdits.object(of: holder) == object
    }

    var waitingEdits: WaitingEdits {
        WaitingEdits(changes: Dictionary(grouping: pending.filter { $0.edits && !$0.changes.isEmpty }, by: \.object).mapValues { $0.flatMap(\.changes) }, marks: marks)
    }

    /// Marks the things that an action waits for: "sending" as long as it goes out as usual, and else "queued".
    func mark() {
        let online = workspace.line != nil
        var now: [String: WaitingEdits.Mark] = [:]
        for entry in workspace.entries where !entry.isQuiet && !entry.needsAnswer {
            if now[entry.object] != .queued { now[entry.object] = OutboxWords.onTheWay([entry], online: online) ? .sending : .queued }
        }
        let old = marks
        guard old != now else { return }
        marks = now
        for object in Set(old.keys).union(now.keys) where old[object] != now[object] { touch(object) }
    }

    private func touch(_ object: String) {
        for node in copy?.tree.nodes.values ?? [:].values where waitingEdits.shows(object, on: node) { node.touch() }
    }

    /// The other fields go with the value under the edits that wait: one of those can still be undone or refused.
    private func onlyChanges(_ act: ScreenAct) -> ScreenAct {
        guard let mine = pending.first(where: { $0.id == act.requestId }), mine.edits, case .object(var value)? = act.value else { return act }
        let landed = fold(pending.filter(\.answered)), changed = Set(mine.changes.map(\.field))
        for id in mine.fields.keys where !changed.contains(id) {
            value[id] = landed[id] ?? copy?.tree.holder(of: id).flatMap { ScreenField.value(id, on: $0) } ?? value[id]
        }
        var act = act
        act.value = .object(value)
        return act
    }

    private func tell(_ problem: String?, in form: String) {
        guard problems[form] != problem else { return }
        problems[form] = problem
        copy?.tree.nodes[form]?.touch()
    }

    private func submitted(_ node: ScreenNode, _ value: JSONValue?) -> [String: JSONValue] {
        if let form = node.form, let values = value?.objectValue {
            let ids = ScreenField.ids(in: form)
            return values.filter { ids.contains($0.key) }
        }
        return Dictionary(uniqueKeysWithValues: ScreenField.ids(of: node).compactMap { id in local.fields[id].map { (id, $0) } })
    }

    private func touch(_ act: PendingAct) {
        for id in act.overlay.keys { copy?.tree.nodes[id]?.touch() }
        for change in act.changes { copy?.tree.holder(of: change.field)?.touch() }
        if !act.changes.isEmpty { touch(act.object) }
    }

    private func act(_ act: ScreenAct, _ press: ScreenPress, _ title: String) async {
        var act = act
        let fields = pending.first { $0.id == act.requestId }?.fields ?? [:]
        if act.seen != nil, let seen = local.seen(by: act.source, of: fields) { (act.seen, act.value) = (seen, act.value?.seeing(seen)) }
        guard let line = workspace.line else { return refuse(act.requestId, press, .offline(action: title)) }
        do {
            let answer: ScreenActed = try await line.call("ui.act", act)
            guard answer.ok else {
                if answer.code == "stale" { changedSince(act, fields, answer) }
                return refuse(act.requestId, press, .said(code: answer.code, message: answer.message ?? ""))
            }
            landed(act.requestId, answer)
            effect(.acted(press, answer))
        } catch {
            refuse(act.requestId, press, ScreenRefusal(error, action: title))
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
        if case .said(_, let message) = refusal, !message.isEmpty, let form = copy?.tree.nodes[press.node], form.type == "form", !form.asksApart, form.props["autosave"]?.boolValue != true {
            tell(message, in: form.id)
            return drop { $0.id == id }
        }
        drop { $0.id == id }
        effect(.refused(press, refusal))
    }

    private func enqueue(_ act: ScreenAct, _ press: ScreenPress, _ object: String, _ title: String) async {
        let node = copy?.tree.nodes[act.node]
        guard !workspace.isEnded else { return refuse(act.requestId, press, .notStored) }
        let mine = pending.first { $0.id == act.requestId }
        let fields = mine?.fields ?? [:], changes = mine?.changes ?? []
        let words = (act.value?.stringValue).map { [$0] } ?? changes.compactMap(\.mine.stringValue)
        let before = local
        var left = local
        let leaves = ["form", "button"].contains(node?.type) && node?.form?.props["autosave"]?.boolValue != true
        if leaves { left.clear(fields) }
        let draft = local.draft.map { ActionDraft(ref: ref, value: $0, left: left.draft) }
        do {
            try await workspace.queue.enqueue(QueuedAction(
                act: act, computer: ref.workspace.computer, object: object, title: title, at: workspace.now(),
                text: words.isEmpty ? nil : words.joined(separator: "\n"), check: copy?.tree.meta?["title"]?.stringValue, changes: changes, draft: draft
            ))
        } catch {
            for change in changes where [nil, .string("")].contains(local.fields[change.field]) { set(change.field, change.mine) }
            switch error as? OutboxError {
            case .refused(let answer):
                if answer.code == "stale" { changedSince(act, fields, answer) }
                return refuse(act.requestId, press, .said(code: answer.code, message: answer.message ?? ""))
            case .notKept(mayHaveRun: true): return refuse(act.requestId, press, .mayHaveRun(action: title))
            default: return refuse(act.requestId, press, .notStored)
            }
        }
        let typed = local != before
        if leaves { clear(fields) }
        if typed { saveDraft() }
        settleTree()
        if workspace.line == nil, mine?.opening == opening { leave(node) }
    }

    private func leave(_ node: ScreenNode?) {
        guard uses > 0, node?.form?.cancels == true, local.fields.isEmpty else { return }
        effect(.pop)
    }

    func settled(_ id: String, _ answer: ScreenActed) {
        guard pending.contains(where: { $0.id == id }) else { return }
        guard answer.ok else { return drop { $0.id == id } }
        landed(id, answer)
    }

    private func landed(_ id: String, _ answer: ScreenActed) {
        var follows = false, isSameOpening = false
        let late = pending.first { $0.id == id }.flatMap { copy?.tree.nodes[$0.node] }
        if let at = pending.firstIndex(where: { $0.id == id }) {
            isSameOpening = uses > 0 && pending[at].opening == opening
            follows = isSameOpening && pending[at].pressed.map { workspace.now().timeIntervalSince($0) <= Self.followFor } ?? false
            (pending[at].answered, pending[at].seen) = (true, answer.seen)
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

    func queued(_ entries: [QueuedAction]) {
        guard loaded else { return }
        defer {
            mark()
            draw()
        }
        let open: Set<QueuedAction.State> = [.waiting, .sending, .retrying]
        let ended = Set(entries.filter { !open.contains($0.state) }.map(\.id))
        if pending.contains(where: { ended.contains($0.id) }) { drop { ended.contains($0.id) } }
        for entry in entries where open.contains(entry.state) && entry.act.workspace == ref.workspace.workspace {
            if let at = pending.firstIndex(where: { $0.id == entry.id }) {
                guard pending[at].changes != entry.changes else { continue }
                pending[at].changes = entry.changes
                touch(pending[at])
                settleTree()
                continue
            }
            var overlay: [String: [JSONValue]] = [:]
            let isOwn = entry.act.route == ref.route && (entry.act.params ?? [:]) == ref.params
            guard isOwn || !entry.changes.isEmpty else { continue }
            if isOwn, let node = copy?.tree.nodes[entry.act.node], let event = ActionPlan.event(entry.act.action, on: node) {
                var scope = scope(node, entry.act.item)
                scope.state = entry.act.state?.objectValue ?? scope.state
                let values = entry.act.value?.objectValue ?? [:]
                let fields = scope.fields
                scope.fields = { values[$0] ?? fields($0) }
                overlay = ActionPlan.overlay(event) { [scope] in Expression($0)?.value(in: scope) ?? .null }
            }
            add(entry.act, of: entry.object, overlay, changes: entry.changes, queued: true, pressed: nil)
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
        return nodes.values.first { ScreenField.ids(of: $0).contains(field) }
    }
}

extension JSONValue {
    fileprivate func seeing(_ seen: String) -> JSONValue {
        guard case .object(var fields) = self else { return self }
        fields["seen"] = .string(seen)
        return .object(fields)
    }
}
