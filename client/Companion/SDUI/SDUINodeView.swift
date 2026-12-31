import SwiftUI

import CompanionKit

@MainActor
struct SDUIContext {
    let slot: String
    let send: (String, String, JSONValue?) async -> Void
    let open: (String) -> Void
    var openLink: ((String) -> Void)? = nil
    var draft: ((String, JSONValue) -> Void)? = nil
    /// The layout of the screen that holds the node.
    var layout: ScreenBehaviour.Layout? = nil

    var mainSlot: String? {
        guard slot.hasSuffix(".sidebar") else { return nil }
        return String(slot.dropLast("sidebar".count)) + "main"
    }

    func fire(_ node: SDUINode, _ trigger: ClubmateProtocol.UIAction.Trigger) async {
        let event = ClubmateProtocol.UIAction.event(for: node, trigger: trigger, slot: slot, workspaceID: "")
        if event.action == "openDoc", let openLink, let path = event.value.stringValue, !WikiCommand.showsOverlay(path) { return openLink(path) }
        await send(event.nodeId, event.action, event.value)
    }

    func opens(_ item: SDUIItem) -> Bool {
        guard !item.disabled, !["arrow.up", "arrow.down"].contains(item.icon), let section = PagePush.section(ofSlot: slot) else { return false }
        return Destination.leaves(item.activity, slot: slot) != nil || PagePush.page(of: item.activity, section: section) != nil
    }

    func openPage(_ activity: String?) {
        guard let section = PagePush.section(ofSlot: slot), let page = PagePush.page(of: activity, section: section) else { return }
        open(page)
    }

    func select(_ node: SDUINode, _ id: String, activity: String? = nil) async {
        if mainSlot != nil {
            if PagePush.section(ofSlot: slot).flatMap({ PagePush.page(of: activity, section: $0) }) != nil { openPage(activity) } else { open(id) }
        }
        await fire(node, .select(id))
    }

    func changed(_ node: SDUINode, _ trigger: ClubmateProtocol.UIAction.Trigger, in form: SDUIFormState?) async {
        if let id = node.id, let form {
            form.values[id] = trigger.value
            draft?(id, trigger.value)
        }
        if form == nil || node.string("action") != nil { await fire(node, trigger) }
        if let form, form.autosave { await form.send() }
    }

    func run(_ work: @escaping @MainActor (SDUIContext) async -> Void) {
        Task { @MainActor in await work(self) }
    }
}

enum SDUIKind: String, CaseIterable {
    case asideFold, radio, sheet, toolOffer, connectRepo = "request.connectRepo", land = "request.land", repos, impact, crumb
    case stack, split, scroll, spacer, divider, tabs, list, tree, table, sparkline, progress, text, badge, icon, markdown, document, diffLines
    case button, textField, toggle, select, form, surface, header, empty, card
    case transcript, message, plan, toolCard, permissionCard, composer, keys, offer
    case board, route, timebar, timedays, cardpaths, parts, decision, choice, shots, ask, screen, waiting, waitingRow

    @MainActor static let versions = Dictionary(uniqueKeysWithValues: (allCases.map(\.rawValue) + MacOnlyCaption.types).map { ($0, 1) })
}

struct SDUINodeView: View {
    let node: SDUINode
    let context: SDUIContext

    private let quiet: SDUINode?

    init(node: SDUINode, context: SDUIContext) {
        self.node = node
        self.context = context
        quiet = node.type == "keys" && node.bool("quiet") == true && self.node.type != node.type ? node : nil
    }

    var body: some View {
        if let quiet {
            drawn
                .environment(\.sduiQuiet, true)
                .environment(\.sduiKeys, quiet)
                .environment(\.pageParts, quiet.children.lazy.compactMap(PageParts.init).first)
        } else {
            drawn
        }
    }

    @ViewBuilder
    private var drawn: some View {
        if let kind = SDUIKind(rawValue: node.type) {
            content(kind)
        } else if MacOnlyCaption.types.contains(node.type), node.children.isEmpty {
            macOnly
        } else if MacOnlyCaption.types.contains(node.type) {
            VStack(alignment: .leading, spacing: 12) {
                macOnly
                SDUIChildren(node: node, context: context)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            SDUIPlaceholder(type: node.type)
        }
    }

    @ViewBuilder
    private var macOnly: some View {
        if let title = node.string("title"), ["runstrip", "lanes"].contains(node.type), !title.isEmpty {
            DrawnRunsSummary(node: node, title: title)
        } else if node.type == "graph", node.props["nodes"]?.arrayValue?.isEmpty == false {
            VStack(alignment: .leading, spacing: 8) {
                MacOnlyCaption(type: node.type)
                GraphNodeList(node: node, context: context)
            }
        } else if !MacOnlyCaption.ghostOnly(node) {
            MacOnlyCaption(type: node.type)
        }
    }

    @ViewBuilder
    private func content(_ kind: SDUIKind) -> some View {
        switch kind {
        case .stack: StackNode(node: node, context: context)
        case .split: SplitNode(node: node, context: context)
        case .scroll: ScrollNode(node: node, context: context)
        case .spacer: Spacer(minLength: 0)
        case .divider: DividerNode()
        case .card: CardNode(node: node, context: context)
        case .form: FormNode(node: node, context: context)
        case .tabs: TabsNode(node: node, context: context)
        case .list: ListNode(node: node, context: context)
        case .tree: TreeNode(node: node, context: context)
        case .table: if node.tableColumnLayout { ColumnTable(node: node, context: context) } else { TableNode(node: node, context: context) }
        case .text: TextNode(node: node)
        case .diffLines: DiffLinesNode(node: node)
        case .badge: BadgeNode(node: node)
        case .icon: IconNode(node: node)
        case .markdown: MarkdownNode(node: node, context: context)
        case .document: DocumentNode(node: node, context: context)
        case .sparkline: SparklineNode(node: node)
        case .progress: ProgressNode(node: node)
        case .header: HeaderNode(node: node, context: context)
        case .empty: EmptyNode(node: node, context: context)
        case .surface: SurfacePlaceholder()
        case .button: ButtonNode(node: node, context: context)
        case .waiting: WaitingNode(node: node, context: context)
        case .waitingRow: EmptyView()
        case .textField: TextFieldNode(node: node, context: context)
        case .toggle: ToggleNode(node: node, context: context)
        case .select: SelectNode(node: node, context: context)
        case .transcript: TranscriptNode(node: node, context: context)
        case .message: MessageNode(node: node, context: context)
        case .plan: PlanNode(node: node)
        case .toolCard: ToolCardNode(node: node, context: context)
        case .permissionCard: PermissionCardNode(node: node, context: context)
        case .composer: ComposerNode(node: node, context: context)
        case .keys: KeysNode(node: node, context: context)
        case .offer, .toolOffer, .asideFold, .radio, .sheet, .connectRepo, .land, .repos, .impact, .crumb:
            AgentCardNode(node: node, context: context).id(node.id)
        case .board: BoardNode(node: node, context: context)
        case .route: RouteNode(node: node, context: context)
        case .timebar: TimebarNode(node: node)
        case .timedays: TimeDaysNode(node: node, context: context)
        case .cardpaths: CardPathsNode(node: node, context: context)
        case .parts: PartsNode(node: node, context: context)
        case .shots: ShotsNode(node: node)
        case .decision: DecisionNode(node: node, context: context)
        case .choice: ChoiceNode(node: node, context: context)
        case .ask: AskNode(node: node, context: context)
        case .screen: EmbeddedScreen(node: node, context: context)
        }
    }
}

struct SDUIChildren: View {
    let node: SDUINode
    let context: SDUIContext

    var body: some View {
        ForEach(node.identifiedChildren) { child in
            SDUINodeView(node: child.node, context: context)
        }
    }
}

@MainActor
@Observable
final class SDUIFormState {
    static let typingDelay = Duration.milliseconds(600)

    var values: [String: JSONValue] = [:]
    var openChoice: String?
    /// The rows that the person opened in this form.
    var openRows: Set<String> = []
    private(set) var save = UIFormSave()
    private(set) var needsAny: [String] = []
    var hold = UIFormHold()
    private(set) var counter: FormCounter?
    private(set) var others: [String: String] = [:]
    private(set) var questions: [String] = []
    @ObservationIgnored private(set) var autosave = false
    @ObservationIgnored private var accordion = false
    @ObservationIgnored private var keeps = false
    @ObservationIgnored private var seeds: [String: ChoiceSeed] = [:]
    @ObservationIgnored private var touched: Set<String> = []
    @ObservationIgnored private var node = SDUINode(type: "form")
    @ObservationIgnored private var context: SDUIContext?
    @ObservationIgnored private var pending: Task<Void, Never>?

    var saving: Bool { save.saving && autosave }
    var id: String? { node.id }
    var collected: JSONValue { UIForm.collect(values, in: node) }
    var unanswered: Bool { hold.holds(values) || !needsAny.isEmpty && !needsAny.contains { UIForm.holds(values[$0]) } }
    var sendLabel: String? { counter?.sendLabel(values, others: others) }
    var unsent: Bool { save.dirty || !autosave && touched.contains { UIForm.holds(values[$0]) } }
    var pickedLabel: String? { counter?.pickedLabel(values) }

    func update(_ node: SDUINode, context: SDUIContext) {
        let ids = UIForm.fieldIDs(in: node)
        let old = UIForm.fieldIDs(in: self.node)
        if save.dirty, self.context != nil, !old.isSubset(of: ids) {
            let gone = JSONValue.object(values.filter { old.contains($0.key) })
            let previous = self.node
            context.run { await $0.fire(previous, .submit(gone)) }
        }
        keeps = Decision.find(in: node) != nil
        if !keeps { values = values.filter { ids.contains($0.key) } }
        self.node = node
        self.context = context
        autosave = node.bool("autosave") == true
        accordion = node.bool("accordion") == true
        needsAny = node.props["needsAny"]?.arrayValue?.compactMap(\.stringValue) ?? []
        hold.needsEdit = node.bool("needsEdit") == true
        counter = FormCounter(node.props["counter"])
        others = UIForm.otherIDs(in: node)
        questions = UIForm.questionIDs(in: node)
    }

    func draft(_ id: String?) -> String? {
        guard keeps, let id, touched.contains(id) else { return nil }
        return values[id]?.stringValue
    }

    func typed(_ id: String?) {
        if let id { touched.insert(id) }
        guard autosave else { return }
        save.edited()
        pending?.cancel()
        pending = Task { [weak self] in
            try? await Task.sleep(for: Self.typingDelay)
            guard !Task.isCancelled else { return }
            await self?.send()
        }
    }

    /// A closed row draws no fields, so what it had goes out of date: only what the person changed stays.
    func forget(_ ids: Set<String>) {
        values = values.filter { !ids.contains($0.key) || touched.contains($0.key) }
    }

    func clear() {
        values = [:]
        touched = []
    }

    func submit() {
        guard !unanswered else { return }
        Task { await send() }
    }

    func flush() {
        if save.dirty { submit() }
    }

    func send() async {
        // Return in a text field can submit without pressing the button.
        guard node.bool("disabled") != true, let context else { return }
        pending?.cancel()
        pending = nil
        save.sent()
        if autosave { touched.removeAll() }
        await context.fire(node, .submit(UIForm.collect(values, in: node)))
        save.answered()
    }

    func picks(_ choice: SDUINode) -> [String] {
        switch choice.id.flatMap({ values[$0] }) {
        case .string(let value)?: [value]
        case .array(let items)?: items.compactMap(\.stringValue)
        default: []
        }
    }

    func restore(_ choice: SDUINode) {
        guard let id = choice.id else { return }
        let other = choice.choiceOther()?.id
        let server = ChoiceSeed(choice)
        let local = touched.contains(id) ? ChoiceSeed(picks: picks(choice), other: other.flatMap { values[$0]?.stringValue }) : nil
        let chosen = ChoiceSeed.resolve(draft: local, server: server, seen: seeds[id])
        seeds[id] = server
        store(chosen, in: choice)
    }

    func pick(_ option: String, in choice: SDUINode) {
        guard choice.bool("disabled") != true, let id = choice.id else { return }
        if choice.choiceOptions().contains(where: { $0.more && $0.value == option }) {
            context?.run { [values] in await $0.fire(choice, .submit(.object(values.merging([id: .string(option)]) { $1 }))) }
            return
        }
        var seed = ChoiceSeed(picks: picks(choice), other: choice.choiceOther().flatMap { values[$0.id]?.stringValue })
        let radio = choice.string("style") == "radio"
        if radio {
            seed = ChoiceSeed(picks: [option], other: nil)
        } else if seed.picks.contains(option) {
            seed.picks.removeAll { $0 == option }
        } else {
            seed.picks.append(option)
        }
        commit(seed, in: choice)
        if choice.string("action") != nil {
            context?.run { [values] in await $0.fire(choice, .submit(.object(values))) }
        } else if radio, accordion, choice.string("openAction") == nil, let index = questions.firstIndex(of: id) {
            openChoice = questions[(index + 1)...].first { !UIForm.holds(values[$0]) } ?? openChoice
        }
    }

    func toggleOther(in choice: SDUINode) {
        guard let other = choice.choiceOther() else { return }
        let radio = choice.string("style") == "radio"
        let on = values[other.id] != nil
        commit(ChoiceSeed(picks: radio ? [] : picks(choice), other: on && !radio ? nil : values[other.id]?.stringValue ?? ""), in: choice)
    }

    func open(_ choice: SDUINode) {
        guard let id = choice.id else { return }
        if let action = choice.string("openAction") {
            context?.run { await $0.fire(choice, .named(action, .string(id))) }
        } else {
            openChoice = id
        }
    }

    private func commit(_ seed: ChoiceSeed, in choice: SDUINode) {
        store(seed, in: choice)
        if let id = choice.id { context?.draft?(id, values[id] ?? .string("")) }
        if let other = choice.choiceOther() { context?.draft?(other.id, values[other.id] ?? .null) }
        touched.formUnion([choice.id, choice.choiceOther()?.id].compactMap(\.self))
        if choice.string("openAction") == nil { openChoice = choice.id }
        if autosave {
            save.edited()
            submit()
        }
    }

    private func store(_ seed: ChoiceSeed, in choice: SDUINode) {
        guard let id = choice.id else { return }
        values[id] = choice.string("style") == "radio" ? seed.picks.first.map(JSONValue.string) : .array(seed.picks.map(JSONValue.string))
        if let other = choice.choiceOther() { values[other.id] = seed.other.map(JSONValue.string) }
    }
}

extension EnvironmentValues {
    @Entry var sduiInScroll = false
    @Entry var sduiColumn: CGFloat = .infinity
    @Entry var sduiFramed = false
    @Entry var sduiInset: CGFloat = 16
    @Entry var sduiFlush = false
    @Entry var sduiFacts = false
    @Entry var sduiQuote = false
    @Entry var sduiForm: SDUIFormState?
    @Entry var sduiFormRow = false
    @Entry var sduiFilterRow = false
    /// A select in a row of chips keeps its first option as its label: the pick shows as a chip.
    @Entry var sduiChipRow = false
    @Entry var sduiRowHeight: CGFloat?
    @Entry var sduiKeysTyping: Binding<Bool>?
    @Entry var sduiKeys: SDUINode?
    @Entry var sduiWideButtons = false
}
