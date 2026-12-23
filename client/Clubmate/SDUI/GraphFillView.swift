import AppKit
import Observation
import SwiftUI

import ClubmateKit

@MainActor @Observable final class GraphStage {
    struct Shown {
        let key: GraphKey
        var node: SDUINode
        let title: String?
        let meta: String?
        let dispatch: SDUIDispatch
    }

    private(set) var shown: Shown?

    func open(_ shown: Shown) {
        self.shown = shown
    }

    func update(_ key: GraphKey, _ node: SDUINode) {
        guard shown?.key == key else { return }
        if node.bool("full") == true { shown?.node = node } else { shown = nil }
    }

    func close(_ key: GraphKey) {
        if shown?.key == key { shown = nil }
    }
}

extension EnvironmentValues {
    @Entry var graphStage: GraphStage?
    @Entry var sduiPageHeader: SDUIPageHeader?
}

struct SDUIPageHeader: Equatable {
    let title: String?
    let meta: String?
    let pick: SDUIHeaderPick?

    init?(_ node: SDUINode?) {
        guard let node else { return nil }
        title = node.string("title")
        meta = node.string("meta")
        pick = node.headerPick
    }
}

extension View {
    func graphStage(lights: Bool = false) -> some View {
        modifier(GraphStageHost(lights: lights))
    }

    func graphFullScreen(_ node: SDUINode, focused: FocusState<Bool>.Binding) -> some View {
        modifier(GraphFullSource(node: node, focused: focused))
    }
}

private struct GraphStageHost: ViewModifier {
    let lights: Bool

    @State private var stage = GraphStage()
    @Environment(\.paneCovered) private var covered

    func body(content: Content) -> some View {
        content
            .environment(\.graphStage, stage)
            .environment(\.paneCovered, covered || stage.shown != nil)
            .overlay {
                if let shown = stage.shown {
                    GraphFullScreen(shown: shown, lights: lights) { [stage] in stage.close(shown.key) }
                        .environment(\.sduiDispatch, shown.dispatch)
                        .environment(\.graphStage, nil)
                }
            }
    }
}

private struct GraphFullSource: ViewModifier {
    let node: SDUINode
    let focused: FocusState<Bool>.Binding

    @Environment(\.graphStage) private var stage
    @Environment(\.sduiDispatch) private var dispatch

    private var key: GraphKey { GraphKey(node.id, dispatch) }

    func body(content: Content) -> some View {
        content
            .onChange(of: node) { _, node in stage?.update(key, node) }
            .onChange(of: stage?.shown?.key == key) { was, now in
                if was, !now { focused.wrappedValue = true }
            }
            .onDisappear { stage?.close(key) }
    }
}

extension GraphKey {
    init(_ node: String?, _ dispatch: SDUIDispatch) {
        self.init(workspace: dispatch.workspaceID, slot: dispatch.slot, node: node)
    }
}

extension GraphStage {
    func open(_ node: SDUINode, header: SDUIPageHeader?, dispatch: SDUIDispatch) {
        open(Shown(key: GraphKey(node.id, dispatch), node: node, title: header?.title, meta: header?.meta, dispatch: dispatch))
    }
}

struct GraphFullButton: View {
    let leaves: Bool
    let action: () -> Void

    var body: some View {
        GraphZoomButton(label: leaves ? "Leave full screen" : "Full screen", icon: leaves ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right", help: leaves ? "Leave full screen  ⇧Z" : "Full screen  ⇧Z", action: action)
            .testNode("graph.fullToggle", role: "button")
    }
}

private struct GraphFullScreen: View {
    let shown: GraphStage.Shown
    let lights: Bool
    let close: () -> Void

    @Environment(\.theme) private var theme
    @Environment(\.windowFullScreen) private var windowFullScreen

    var body: some View {
        GraphFillNodeView(node: shown.node, leave: close) { zoomBar in
            HStack(spacing: theme.spacing.m) {
                HeaderBackChip(label: shown.node.string("fullBack") ?? "Back", id: "graph.fullBack", action: close)
                if let title = shown.title, !title.isEmpty {
                    Text(title)
                        .font(theme.page)
                        .foregroundStyle(theme.foreground)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(title)
                        .layoutPriority(1)
                }
                if let meta = shown.meta, !meta.isEmpty {
                    Text(meta)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .help(meta)
                }
                Spacer(minLength: theme.spacing.xl)
                zoomBar.fixedSize()
            }
            .padding(.leading, theme.gutter + (lights && !windowFullScreen ? WindowLights.inset : 0))
            .padding(.trailing, theme.gutter)
            .frame(maxWidth: .infinity, minHeight: theme.header + theme.spacing.l)
            .background { WindowDragArea() }
            .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(theme.background)
        .contentShape(Rectangle())
        .keyMonitor(active: true) { event in
            let plain = event.modifierFlags.intersection([.command, .control, .option]).isEmpty
            guard plain, event.keyCode == 53 || event.characters == "Z" else { return false }
            if event.keyCode == 53, GraphViews.shared.escape(shown.key) { return true }
            close()
            return true
        }
        .testNode("graph.full", role: "overlay", label: shown.title)
    }
}

@MainActor final class GraphFillCache {
    enum Picture {
        case path(GraphPathLayout)
        case fill(GraphFillLayout)

        var order: [String] {
            switch self {
            case .path(let layout): layout.order
            case .fill(let layout): layout.order
            }
        }

        var cards: [String: CGRect] {
            switch self {
            case .path(let layout): layout.cards
            case .fill(let layout): layout.cards
            }
        }

        var size: CGSize {
            switch self {
            case .path(let layout): layout.size
            case .fill(let layout): layout.size
            }
        }

        var scale: CGFloat {
            switch self {
            case .path(let layout): layout.scale
            case .fill(let layout): layout.scale
            }
        }

        var names: Bool {
            if case .path(let layout) = self { return layout.detail == .names }
            return false
        }
    }

    private struct Size: Equatable {
        let pane: CGSize
        let rest: CGSize
        let font: CGFloat
        let family: String?
    }

    var offset = CGPoint.zero

    private var node: SDUINode?
    private var parsed = SDUIGraph(nodes: [], edges: [])
    private var placed: (size: Size, picture: Picture)?
    private var strip: (width: CGFloat, font: CGFloat, family: String?, height: CGFloat)?

    func graph(_ node: SDUINode) -> SDUIGraph {
        guard node != self.node else { return parsed }
        self.node = node
        parsed = node.graph() ?? SDUIGraph(nodes: [], edges: [])
        placed = nil
        strip = nil
        return parsed
    }

    func strip(_ graph: SDUIGraph, width: CGFloat, theme: Theme) -> CGFloat {
        if let strip, strip.width == width, strip.font == theme.typeSize, strip.family == theme.uiFamily { return strip.height }
        let height = StripMeasure(graph: graph, width: width, theme: theme).tallest
        strip = (width, theme.typeSize, theme.uiFamily, height)
        return height
    }

    func picture(_ graph: SDUIGraph, pane: CGSize, rest: CGSize, theme: Theme) -> Picture {
        let size = Size(pane: pane, rest: rest, font: theme.typeSize, family: theme.uiFamily)
        if let placed, placed.size == size { return placed.picture }
        let k = theme.uiSize / 12
        let fit = { (size: CGSize) in CGSize(width: size.width / k, height: size.height / k) }
        let picture: Picture
        if graph.path != nil {
            let font: [NSAttributedString.Key: Any] = [.font: theme.nsFont(size: theme.typeSize, bold: true)]
            picture = .path(GraphPathLayout(graph: graph, pane: fit(pane), rest: fit(rest)) { ($0 as NSString).size(withAttributes: font).width / k })
        } else {
            picture = .fill(GraphFillLayout(flow: graph.flow, pane: fit(pane), rest: fit(rest)))
        }
        placed = (size, picture)
        return picture
    }
}

struct GraphFillNodeView<Bar: View>: View {
    let node: SDUINode
    var leave: (() -> Void)?
    @ViewBuilder let bar: (AnyView) -> Bar

    @State private var pinch: CGFloat?
    @State private var position = ScrollPosition()
    @State private var cache = GraphFillCache()
    @FocusState private var focused: Bool
    @Environment(\.isFocused) private var paneFocused
    @Environment(\.paneFocusOwner) private var focusOwner
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.keysHints) private var keysHints
    @Environment(\.keysHandle) private var keysHandle
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.sduiPageHeader) private var header
    @Environment(\.graphStage) private var stage
    @Environment(\.theme) private var theme

    private static var least: CGFloat { 320 }
    private static var mostStrip: CGFloat { 0.45 }
    private static var columnRoom: CGFloat { 860 }

    private var id: String { (node.id ?? "") + (leave == nil ? "" : "/full") }
    private var key: GraphKey { GraphKey(node.id, dispatch) }
    private var views: GraphViews { .shared }
    private var full: Bool { node.bool("full") == true && (leave != nil || stage != nil) }

    var body: some View {
        let graph = cache.graph(node)
        let steps = graph.pickable
        GeometryReader { geo in
            let wide = graph.path != nil && geo.size.width >= Self.columnRoom * theme.uiSize / 12
            let strip = !wide && (views.state.picked(key) != nil || !node.children.isEmpty)
            let foot = leave == nil ? graph.foot : []
            VStack(spacing: 0) {
                GeometryReader { inner in
                    content(graph, size: inner.size, wide: wide, strip: strip, hidden: strip ? foot.first : nil)
                }
                if !foot.isEmpty { GraphFoot(lines: strip ? Array(foot.dropFirst()) : foot) }
            }
        }
        .frame(maxWidth: .infinity, minHeight: Self.least, maxHeight: .infinity)
        .graphFullScreen(node, focused: $focused)
        .onChange(of: steps, initial: true) { _, steps in views.present(key, steps) }
        .onChange(of: paneFocused) { _, value in
            if value, leave == nil, focusOwner == nil || focusOwner == node.id { focused = true }
        }
        .onChange(of: keysFocused, initial: true) { _, value in
            if value, leave == nil { focused = true }
        }
        .task {
            if leave != nil { focused = true }
        }
    }

    private func content(_ graph: SDUIGraph, size: CGSize, wide: Bool, strip: Bool, hidden: String?) -> some View {
        let k = theme.uiSize / 12
        let waits = !node.children.isEmpty
        let barHeight = theme.header + theme.spacing.l
        let column = wide ? (leave != nil ? 320 : waits ? 340 : 300) * k : 0
        let stripHeight = strip ? stripHeight(graph, size: CGSize(width: size.width, height: size.height - barHeight)) : 0
        let pane = CGSize(width: max(0, size.width - column - (wide ? 1 : 0)), height: max(0, size.height - barHeight - stripHeight))
        let hint = hidden == nil ? 0 : GraphFoot.line(theme)
        let rest = strip && !waits ? CGSize(width: pane.width, height: max(0, pane.height + stripHeight - hint)) : pane
        let picture = cache.picture(graph, pane: pane, rest: rest, theme: theme)
        let zoom = pinch.map { GraphViewState.clamp((views.state.zoom(id) ?? picture.scale) * $0) } ?? views.state.zoom(id) ?? picture.scale
        let picked = views.state.picked(key).flatMap(graph.node)
        let move = views.state.move(key)
        let controls = bar(AnyView(zoomBar(zoom))).frame(height: barHeight)
        let details = StepDetails(graph: graph, picked: picked, move: move, names: picture.names, node: node) { select($0) } open: { open(picked) } close: { views.pick(key, nil) }
        return VStack(spacing: 0) {
            if leave != nil { controls }
            HStack(spacing: 0) {
                VStack(spacing: 0) {
                    if leave == nil { controls }
                    diagram(graph, picture: picture, zoom: zoom, pane: pane, picked: picked, move: move)
                }
                if wide {
                    theme.border.frame(width: 1)
                    details.column.frame(width: column)
                }
            }
            if strip {
                details.strip
                    .frame(height: stripHeight)
                    .overlay(alignment: .top) { theme.border.frame(height: 1) }
            }
        }
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .keyMonitor(active: focused) { handle($0, graph: graph, order: picture.order, zoom: zoom) }
        .reportsFocus((views.hints(header, dispatch) ?? keysHints).map(FocusedPane.keys) ?? .graph(history: false, opens: false, full: full), focused)
    }

    private func stripHeight(_ graph: SDUIGraph, size: CGSize) -> CGFloat {
        let least = (graph.path == nil ? 136 : 186) * theme.uiSize / 12
        return min(max(least, cache.strip(graph, width: size.width, theme: theme)), max(least, size.height * Self.mostStrip))
    }

    private func diagram(_ graph: SDUIGraph, picture: GraphFillCache.Picture, zoom: CGFloat, pane: CGSize, picked: SDUIGraph.Node?, move: Int?) -> some View {
        let scale = zoom * theme.uiSize / 12
        let chosen = move.flatMap { move in picked?.marks.pick.flatMap { $0.moves.indices.contains(move) ? $0.moves[move] : nil } }
        return ScrollView([.horizontal, .vertical]) {
            Group {
                switch picture {
                case .path(let layout):
                    GraphPathView(graph: graph, layout: layout, scale: scale, zoom: zoom, picked: picked?.id, target: chosen?.step.id, select: select)
                case .fill(let layout):
                    GraphFillDiagram(flow: graph.flow, layout: layout, scale: scale, zoom: zoom, picked: picked?.id, move: chosen, picks: !graph.pickable.isEmpty, open: select)
                        .environment(\.theme, theme.scaled(theme.uiSize * zoom))
                }
            }
            .frame(minWidth: pane.width, minHeight: pane.height)
        }
        .scrollBounceBehavior(.basedOnSize, axes: [.horizontal, .vertical])
        .frame(width: pane.width, height: pane.height)
        .clipped()
        .background(WheelZoom { factor in views.setZoom(id, zoom * factor) })
        .gesture(
            MagnifyGesture()
                .onChanged { pinch = $0.magnification }
                .onEnded { value in
                    views.setZoom(id, (views.state.zoom(id) ?? picture.scale) * value.magnification)
                    pinch = nil
                }
        )
        .scrollPosition($position)
        .onScrollGeometryChange(for: CGPoint.self) { $0.contentOffset } action: { cache.offset = $1 }
        .onChange(of: chosen?.step.id ?? picked?.id, initial: true) { _, card in
            guard let rect = card.flatMap({ picture.cards[$0] }) else { return }
            let card = rect.applying(CGAffineTransform(scaleX: scale, y: scale))
            let content = CGSize(width: picture.size.width * scale, height: picture.size.height * scale)
            if let point = GraphViewState.reveal(card, of: content, in: pane, at: cache.offset, margin: theme.spacing.xl) {
                position.scrollTo(point: point)
            }
        }
    }

    private func zoomBar(_ zoom: CGFloat) -> some View {
        HStack(spacing: theme.spacing.xs) {
            GraphZoomControls(id: id, zoom: zoom, fit: "Fit to the pane  0")
            if full {
                GraphFullButton(leaves: leave != nil) {
                    if let leave { leave() } else { stage?.open(node, header: header, dispatch: dispatch) }
                }
            }
        }
    }

    private func select(_ step: String) {
        focused = true
        views.pick(key, step)
    }

    private func open(_ card: SDUIGraph.Node?) {
        guard let card, card.marks.pick?.open != nil else { return }
        views.keep(key)
        dispatch(node, .named("open", .string(card.id)))
        leave?()
    }

    private func handle(_ event: NSEvent, graph: SDUIGraph, order: [String], zoom: CGFloat) -> Bool {
        guard event.modifierFlags.intersection([.command, .control, .option]).isEmpty else { return keysHandle?(event) ?? false }
        let picked = views.state.picked(key).flatMap(graph.node)
        let picks = !graph.pickable.isEmpty
        let moves = picked?.marks.pick?.moves ?? []
        switch event.keyCode {
        case 53 where views.escape(key): return true
        case 36, 76:
            if let move = views.state.move(key), moves.indices.contains(move) {
                if let step = moves[move].step.id { select(step) }
            } else {
                open(picked)
            }
            return true
        case 48 where picks:
            let back = event.modifierFlags.contains(.shift)
            if picked == nil {
                step(back ? -1 : 1, order: order)
            } else if !moves.isEmpty {
                let at = views.state.move(key) ?? (back ? moves.count : -1)
                views.setMove(key, (at + (back ? -1 : 1) + moves.count) % moves.count)
            }
            return true
        case 124, 125: return step(1, order: order)
        case 123, 126: return step(-1, order: order)
        default: break
        }
        switch event.characters {
        case "j": return step(1, order: order)
        case "k": return step(-1, order: order)
        case "-": views.zoom(id, steps: -1, from: zoom)
        case "+", "=": views.zoom(id, steps: 1, from: zoom)
        case "0": views.fit(id)
        case "Z" where full && leave == nil: stage?.open(node, header: header, dispatch: dispatch)
        default: return keysHandle?(event) ?? false
        }
        return true
    }

    @discardableResult
    private func step(_ by: Int, order: [String]) -> Bool {
        guard !cache.graph(node).pickable.isEmpty, !order.isEmpty else { return true }
        let at = views.state.picked(key).flatMap(order.firstIndex) ?? (by > 0 ? -1 : order.count)
        let next = order[min(max(at + by, 0), order.count - 1)]
        if next != views.state.picked(key) || views.state.move(key) != nil { views.pick(key, next) }
        return true
    }
}

extension GraphFillNodeView where Bar == GraphPaneBar {
    init(node: SDUINode) {
        self.init(node: node) { GraphPaneBar(controls: $0) }
    }
}

struct GraphPaneBar: View {
    let controls: AnyView

    @Environment(\.theme) private var theme

    var body: some View {
        controls
            .frame(maxWidth: .infinity, alignment: .trailing)
            .padding(.horizontal, theme.gutter)
    }
}

private struct GraphFillDiagram: View {
    let flow: SDUIFlow
    let layout: GraphFillLayout
    let scale: CGFloat
    let zoom: CGFloat
    let picked: String?
    let move: (kind: SDUIStepGroup.Kind, step: SDUIStepRef)?
    let picks: Bool
    let open: (String) -> Void

    @State private var pointer: (edge: Int, at: CGPoint)?
    @Environment(\.theme) private var theme
    @Environment(\.sduiParent) private var probeParent

    var body: some View {
        let size = CGSize(width: layout.size.width * scale, height: layout.size.height * scale)
        let near = picked.map { flow.neighbours(of: $0) }
        ZStack(alignment: .topLeading) {
            Canvas { context, _ in draw(&context) }
                .modifier(EdgePointer(enabled: flow.edges.contains(where: \.pointable), hit: hit, pointer: $pointer) { _ in })
            ForEach(layout.order, id: \.self) { id in
                if let card = flow.cards.first(where: { $0.id == id }), let rect = layout.cards[id].map(scaled) {
                    GraphFillCard(card: card, look: StepLook(id, picked: picked, target: move?.step.id, near: near), tight: picked == nil ? nil : tight, opens: picks) { open(id) }
                        .frame(width: rect.width, height: rect.height)
                        .testRow("card/\(id)", label: card.label, selected: picked == id)
                        .position(x: rect.midX, y: rect.midY)
                }
            }
            if let tip, let text = flow.edges[tip.edge].tooltip {
                FlowTooltip(text: text, opens: false, k: scale)
                    .testNode("\(probeParent ?? "")/tooltip", role: "tooltip", label: text)
                    .offset(x: max(0, min(tip.at.x + 10 * scale, size.width - 260 * scale)), y: tip.at.y > size.height - 60 * scale ? tip.at.y - 48 * scale : tip.at.y + 14 * scale)
                    .allowsHitTesting(false)
            }
        }
        .frame(width: size.width, height: size.height, alignment: .topLeading)
    }

    private var tight: CGFloat? { zoom < GraphPathLayout.readable ? 10.5 * scale / zoom : nil }

    private var selected: Int? {
        guard let picked, let move, let other = move.step.id else { return nil }
        return flow.edges.firstIndex { edge in
            edge.from == (move.kind.out ? picked : other) && edge.to == (move.kind.out ? other : picked) && (edge.state == .never) == move.kind.dashed
        }
    }

    private var tip: (edge: Int, at: CGPoint)? {
        if let selected, let route = layout.routes.first(where: { $0.edge == selected }) {
            return (selected, scaled(layout.labels[selected] ?? route.middle))
        }
        guard let pointer, flow.edges.indices.contains(pointer.edge) else { return nil }
        return pointer
    }

    private func hit(_ point: CGPoint) -> Int? {
        let at = CGPoint(x: point.x / scale, y: point.y / scale)
        guard !layout.cards.values.contains(where: { $0.contains(at) }) else { return nil }
        return layout.edge(at: at, tolerance: 7)
    }

    private func scaled(_ point: CGPoint) -> CGPoint { CGPoint(x: point.x * scale, y: point.y * scale) }

    private func scaled(_ rect: CGRect) -> CGRect { CGRect(origin: scaled(rect.origin), size: CGSize(width: rect.width * scale, height: rect.height * scale)) }

    private func draw(_ context: inout GraphicsContext) {
        let chosen = selected
        let rank = { (edge: Int) in edge == chosen || edge == pointer?.edge ? 2 : touches(edge) ? 1 : 0 }
        let routes = layout.routes.sorted { (rank($0.edge), $0.edge) < (rank($1.edge), $1.edge) }
        for route in routes {
            let edge = flow.edges[route.edge]
            let (color, width) = ink(route.edge, lit: rank(route.edge) == 2)
            var points = route.points.map(scaled)
            let end = points[points.count - 1], before = points[points.count - 2]
            let length = max(hypot(end.x - before.x, end.y - before.y), 0.001)
            let way = CGVector(dx: (end.x - before.x) / length, dy: (end.y - before.y) / length)
            let tip = CGPoint(x: end.x - way.dx * 3 * scale, y: end.y - way.dy * 3 * scale)
            points[points.count - 1] = tip
            var path = Path()
            path.move(to: points[0])
            for i in stride(from: 1, to: points.count - 2, by: 3) {
                path.addCurve(to: points[i + 2], control1: points[i], control2: points[i + 1])
            }
            let dashed = route.kind == .back || edge.state == .never || edge.state == .ghost || edge.state == .held
            context.stroke(path, with: .color(color), style: StrokeStyle(lineWidth: width * scale, lineCap: .round, lineJoin: .round, dash: dashed ? [3 * scale, 4 * scale] : []))
            FlowArrow.draw(&context, tip: tip, from: CGPoint(x: tip.x - way.dx, y: tip.y - way.dy), size: 5 * scale, color: color, width: 1.4 * scale)
        }
        for route in routes where touches(route.edge) {
            let edge = flow.edges[route.edge]
            guard let label = edge.label, let at = layout.labels[route.edge] else { continue }
            let small = picked == nil ? nil : tight
            FlowChip.draw(&context, label, at: scaled(at), held: edge.state == .held, k: small.map { $0 / 12 } ?? scale, theme: small.map { theme.scaled($0) } ?? theme)
        }
    }

    private func touches(_ edge: Int) -> Bool {
        picked == nil || flow.edges[edge].from == picked || flow.edges[edge].to == picked
    }

    private func ink(_ edge: Int, lit: Bool) -> (Color, CGFloat) {
        if let picked {
            guard touches(edge) else { return (theme.borderStrong, 1.25) }
            return (flow.edges[edge].from == picked ? theme.accent : theme.foreground, lit ? 2.5 : 1.75)
        }
        if lit { return (theme.foreground, 2.25) }
        switch flow.edges[edge].state {
        case .last, .selected: return (theme.accent, 2)
        case .held: return (theme.warning, 2)
        case .dim, .ghost: return (theme.faint, 1.25)
        case .taken, .plain, .never: return (theme.muted, 1.25)
        }
    }
}

enum StepLook: Equatable {
    case plain, picked, target, dim

    init(_ id: String, picked: String?, target: String?, near: Set<String>?) {
        self = id == picked ? .picked : id == target ? .target : near?.contains(id) == false ? .dim : .plain
    }

    var fade: Double { self == .dim ? 0.42 : 1 }
}

extension SDUIFlow {
    func neighbours(of step: String) -> Set<String> {
        Set(edges.flatMap { $0.from == step ? [$0.to] : $0.to == step ? [$0.from] : [] })
    }
}

private struct GraphFillCard: View {
    let card: SDUIFlow.Card
    let look: StepLook
    let tight: CGFloat?
    let opens: Bool
    let open: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let k = theme.uiSize / 12
        let shape = RoundedRectangle(cornerRadius: theme.radius.l)
        Button(action: open) {
            Group {
                if let tight { small(theme.scaled(tight), k: k) } else { regular(k) }
            }
            .opacity(look.fade)
            .padding(.horizontal, 10 * k)
            .padding(.vertical, 9 * k)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(shape.fill(look == .picked ? theme.selected : card.attention ? theme.toneBg(theme.warningInk) : card.pending ? .clear : theme.surface2))
            .background(shape.fill(hovering && opens ? theme.hover : .clear))
            .background(shape.fill(theme.background))
            .overlay {
                if card.attention {
                    shape.strokeBorder(theme.warning, lineWidth: 1.5)
                } else {
                    shape.strokeBorder(look == .target ? theme.foreground : look == .dim ? theme.border : theme.borderStrong, style: StrokeStyle(lineWidth: 1, dash: card.pending ? [4 * k, 3 * k] : []))
                }
            }
            .overlay {
                if look == .picked {
                    RoundedRectangle(cornerRadius: theme.radius.l + 2)
                        .stroke(theme.accent, lineWidth: theme.focusRing)
                        .padding(-2 - theme.focusRing / 2)
                }
            }
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help(card.tooltip ?? [card.label, card.detail, card.kindLabel].compactMap(\.self).joined(separator: "\n"))
        .accessibilityLabel([card.label, card.state, card.detail, card.kindLabel].compactMap(\.self).filter { !$0.isEmpty }.joined(separator: ", "))
        .accessibilityAddTraits(look == .picked ? .isSelected : [])
    }

    private func regular(_ k: CGFloat) -> some View {
        VStack(alignment: .leading, spacing: 3 * k) {
            HStack(alignment: .firstTextBaseline, spacing: 6 * k) {
                if !card.state.isEmpty {
                    FlowGlyph(card: card, size: 13 * k)
                }
                Text(card.label)
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(2)
                    .truncationMode(.tail)
                    .multilineTextAlignment(.leading)
                if let tag = card.tag {
                    Spacer(minLength: 0)
                    StepTag(text: tag, k: k)
                }
            }
            .layoutPriority(2)
            if !card.state.isEmpty {
                FlowStateLine(card: card, k: k)
            }
            if let detail = card.detail {
                Text(detail)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(card.state.isEmpty ? 2 : 1)
                    .truncationMode(.tail)
                    .multilineTextAlignment(.leading)
            }
            if let gate = card.kindLabel {
                GateLine(text: gate, k: k, lines: 2)
                    .layoutPriority(1)
            }
        }
    }

    private func small(_ type: Theme, k: CGFloat) -> some View {
        VStack(alignment: .leading, spacing: k) {
            HStack(alignment: .firstTextBaseline, spacing: 4 * k) {
                if card.kindLabel != nil { GateMark(size: type.uiSize * 0.46, ink: theme.foreground) }
                Text(card.label)
                    .font(type.strong)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(3)
                    .truncationMode(.tail)
                    .multilineTextAlignment(.leading)
                if let tag = card.tag {
                    Spacer(minLength: 0)
                    StepTag(text: tag, k: k)
                }
            }
            .layoutPriority(1)
            if let who = card.marks.short ?? card.detail {
                ViewThatFits(in: .vertical) {
                    Text(who)
                        .font(type.uiSmall)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    Color.clear.frame(height: 0)
                }
            }
        }
    }
}

struct StepTag: View {
    let text: String
    let k: CGFloat

    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .font(theme.uiSmall)
            .foregroundStyle(theme.warningInk)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 6 * k)
            .background(Capsule().fill(theme.toneBg(theme.warningInk)))
    }
}

struct GateMark: View {
    let size: CGFloat
    let ink: Color

    var body: some View {
        Rectangle()
            .strokeBorder(ink, lineWidth: size / 5.5)
            .frame(width: size, height: size)
            .rotationEffect(.degrees(45))
            .alignmentGuide(.firstTextBaseline) { $0.height + size / 11 }
            .padding(.horizontal, size * 0.27)
            .accessibilityHidden(true)
    }
}

struct GateLine: View {
    let text: String
    let k: CGFloat
    var lines: Int?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 5 * k) {
            GateMark(size: 5.5 * k, ink: theme.muted)
                .padding(.trailing, -1.5 * k)
            Text(text)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .lineLimit(lines)
                .truncationMode(.tail)
                .fixedSize(horizontal: false, vertical: lines == nil)
        }
        .accessibilityElement(children: .combine)
    }
}
