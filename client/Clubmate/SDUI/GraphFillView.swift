import AppKit
import Observation
import SwiftUI

import ClubmateKit

@MainActor @Observable final class GraphStage {
    struct Shown {
        let key: String
        var node: SDUINode
        let title: String?
        let meta: String?
        let dispatch: SDUIDispatch
    }

    private(set) var shown: Shown?

    func open(_ shown: Shown) {
        self.shown = shown
    }

    func update(_ key: String, _ node: SDUINode) {
        guard shown?.key == key else { return }
        if node.bool("full") == true { shown?.node = node } else { shown = nil }
    }

    func close(_ key: String) {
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

    init?(_ node: SDUINode?) {
        guard let node else { return nil }
        title = node.string("title")
        meta = node.string("meta")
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

    private var key: String { GraphStage.key(node, dispatch) }

    func body(content: Content) -> some View {
        content
            .onChange(of: node) { _, node in stage?.update(key, node) }
            .onChange(of: stage?.shown?.key == key) { was, now in
                if was, !now { focused.wrappedValue = true }
            }
            .onDisappear { stage?.close(key) }
    }
}

extension GraphStage {
    static func key(_ node: SDUINode, _ dispatch: SDUIDispatch) -> String {
        "\(dispatch.slot)/\(node.id ?? "")"
    }

    func open(_ node: SDUINode, header: SDUIPageHeader?, dispatch: SDUIDispatch) {
        open(Shown(key: Self.key(node, dispatch), node: node, title: header?.title, meta: header?.meta, dispatch: dispatch))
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
            close()
            return true
        }
        .testNode("graph.full", role: "overlay", label: shown.title)
    }
}

struct GraphFillNodeView<Bar: View>: View {
    let node: SDUINode
    var leave: (() -> Void)?
    @ViewBuilder let bar: (AnyView) -> Bar

    @State private var cursor: String?
    @State private var edgeCursor: Int?
    @State private var pinch: CGFloat?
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

    private var id: String { (node.id ?? "") + (leave == nil ? "" : "/full") }
    private var views: GraphViews { .shared }
    private var full: Bool { node.bool("full") == true && (leave != nil || stage != nil) }

    var body: some View {
        let graph = node.graph() ?? SDUIGraph(nodes: [], edges: [])
        let flow = graph.flow
        GeometryReader { geo in
            let k = theme.uiSize / 12
            let barHeight = theme.header + theme.spacing.l
            let pane = CGSize(width: geo.size.width, height: max(0, geo.size.height - barHeight))
            let layout = GraphFillLayout(flow: flow, pane: CGSize(width: pane.width / k, height: pane.height / k))
            let base = views.state.zoom(id) ?? layout.scale
            let zoom = pinch.map { GraphViewState.clamp(base * $0) } ?? base
            let edges = flow.edges.indices.filter { index in flow.edges[index].pointable && layout.routes.contains { $0.edge == index } }
            VStack(spacing: 0) {
                bar(AnyView(zoomBar(zoom)))
                    .frame(height: barHeight)
                diagram(flow, layout: layout, zoom: zoom, pane: pane, opens: !graph.isStatic)
            }
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .keyMonitor(active: focused) { handle($0, flow: flow, layout: layout, opens: !graph.isStatic, edges: edges, zoom: zoom) }
            .reportsFocus(keysHints.map(FocusedPane.keys) ?? .graph(history: false, edges: !edges.isEmpty, opens: !graph.isStatic, full: full), focused)
            .onChange(of: focused) { _, value in
                guard value, cursor.map(layout.order.contains) != true else { return }
                cursor = flow.cards.first { $0.attention && layout.order.contains($0.id) }?.id ?? layout.order.first
            }
        }
        .frame(maxWidth: .infinity, minHeight: Self.least, maxHeight: .infinity)
        .graphFullScreen(node, focused: $focused)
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

    private func diagram(_ flow: SDUIFlow, layout: GraphFillLayout, zoom: CGFloat, pane: CGSize, opens: Bool) -> some View {
        ScrollViewReader { proxy in
            ScrollView([.horizontal, .vertical]) {
                GraphFillDiagram(flow: flow, layout: layout, scale: zoom * theme.uiSize / 12, cursor: focused ? cursor : nil, edgeCursor: focused ? edgeCursor : nil, opens: opens) { card in
                    focused = true
                    edgeCursor = nil
                    cursor = card
                    if opens { dispatch(node, .named("open", .string(card))) }
                } openEdge: { edge in
                    focused = true
                    edgeCursor = edge
                    FlowKeys.openEdge(flow, edge) { dispatch(node, $0) }
                }
                .environment(\.theme, theme.scaled(theme.uiSize * zoom))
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
                        views.setZoom(id, (views.state.zoom(id) ?? layout.scale) * value.magnification)
                        pinch = nil
                    }
            )
            .onChange(of: cursor) { _, card in
                if let card { withAnimation(Motion.disclosure) { proxy.scrollTo(card) } }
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

    private func handle(_ event: NSEvent, flow: SDUIFlow, layout: GraphFillLayout, opens: Bool, edges: [Int], zoom: CGFloat) -> Bool {
        guard event.modifierFlags.intersection([.command, .control, .option]).isEmpty else { return keysHandle?(event) ?? false }
        if !opens, edgeCursor == nil, event.keyCode == 36 || event.keyCode == 76 {
            return true
        }
        if FlowKeys.handle(event, flow: flow, order: layout.order, edges: edges, cursor: &cursor, edgeCursor: &edgeCursor, send: { dispatch(node, $0) }) {
            return true
        }
        switch event.characters {
        case "-": views.zoom(id, steps: -1, from: zoom)
        case "+", "=": views.zoom(id, steps: 1, from: zoom)
        case "0": views.fit(id)
        case "Z" where full && leave == nil: stage?.open(node, header: header, dispatch: dispatch)
        default: return keysHandle?(event) ?? false
        }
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
    let cursor: String?
    let edgeCursor: Int?
    let opens: Bool
    let open: (String) -> Void
    let openEdge: (Int) -> Void

    @State private var pointer: (edge: Int, at: CGPoint)?
    @Environment(\.theme) private var theme
    @Environment(\.sduiParent) private var probeParent

    var body: some View {
        let size = CGSize(width: layout.size.width * scale, height: layout.size.height * scale)
        ZStack(alignment: .topLeading) {
            Canvas { context, _ in draw(&context) }
                .modifier(EdgePointer(enabled: flow.edges.contains(where: \.pointable), hit: hit, pointer: $pointer) { edge in
                    if flow.edges[edge].ref != nil { openEdge(edge) }
                })
            ForEach(layout.order, id: \.self) { id in
                if let card = flow.cards.first(where: { $0.id == id }), let rect = layout.cards[id].map(scaled) {
                    GraphFillCard(card: card, focused: edgeCursor == nil && cursor == id, opens: opens) { open(id) }
                        .frame(width: rect.width, height: rect.height)
                        .testRow("card/\(id)", label: card.label, selected: edgeCursor == nil && cursor == id)
                        .id(id)
                        .position(x: rect.midX, y: rect.midY)
                }
            }
            if let tip, let text = flow.edges[tip.edge].tooltip {
                FlowTooltip(text: text, opens: flow.edges[tip.edge].ref != nil, k: scale)
                    .testNode("\(probeParent ?? "")/tooltip", role: "tooltip", label: text)
                    .offset(x: max(0, min(tip.at.x + 10 * scale, size.width - 260 * scale)), y: tip.at.y > size.height - 60 * scale ? tip.at.y - 48 * scale : tip.at.y + 14 * scale)
                    .allowsHitTesting(false)
            }
        }
        .frame(width: size.width, height: size.height, alignment: .topLeading)
    }

    private var tip: (edge: Int, at: CGPoint)? {
        if let edgeCursor, let route = layout.routes.first(where: { $0.edge == edgeCursor }) {
            return (edgeCursor, scaled(layout.labels[edgeCursor] ?? route.middle))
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
        let lit = { (edge: Int) in edge == edgeCursor || edge == pointer?.edge }
        let routes = layout.routes.sorted { (lit($0.edge) ? 1 : 0, $0.edge) < (lit($1.edge) ? 1 : 0, $1.edge) }
        for route in routes {
            let edge = flow.edges[route.edge]
            let (color, width) = ink(edge.state, lit: lit(route.edge))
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
        for route in routes {
            let edge = flow.edges[route.edge]
            guard let label = edge.label, let at = layout.labels[route.edge] else { continue }
            FlowChip.draw(&context, label, at: scaled(at), held: edge.state == .held, k: scale, theme: theme)
        }
    }

    private func ink(_ state: SDUIFlow.EdgeState, lit: Bool) -> (Color, CGFloat) {
        if lit { return (theme.foreground, 2.25) }
        switch state {
        case .last, .selected: return (theme.accent, 2)
        case .held: return (theme.warning, 2)
        case .dim, .ghost: return (theme.faint, 1.25)
        case .taken, .plain, .never: return (theme.muted, 1.25)
        }
    }
}

private struct GraphFillCard: View {
    let card: SDUIFlow.Card
    let focused: Bool
    let opens: Bool
    let open: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        let k = theme.uiSize / 12
        let shape = RoundedRectangle(cornerRadius: theme.radius.l)
        Button(action: open) {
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
                        Text(tag)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.warningInk)
                            .lineLimit(1)
                            .fixedSize()
                            .padding(.horizontal, 6 * k)
                            .background(Capsule().fill(theme.toneBg(theme.warningInk)))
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
                        .lineLimit(card.state.isEmpty && card.kindLabel == nil ? 2 : 1)
                        .truncationMode(.tail)
                        .multilineTextAlignment(.leading)
                }
                if let gate = card.kindLabel {
                    GateLine(text: gate, k: k, lines: 2)
                        .layoutPriority(1)
                }
            }
            .padding(.horizontal, 10 * k)
            .padding(.vertical, 9 * k)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(shape.fill(card.attention ? theme.toneBg(theme.warningInk) : card.pending ? .clear : theme.surface2))
            .background(shape.fill(hovering && opens ? theme.hover : .clear))
            .background(shape.fill(theme.background))
            .overlay {
                if card.attention {
                    shape.strokeBorder(theme.warning, lineWidth: 1.5)
                } else {
                    shape.strokeBorder(theme.borderStrong, style: StrokeStyle(lineWidth: 1, dash: card.pending ? [4 * k, 3 * k] : []))
                }
            }
            .overlay {
                if focused {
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
    }
}

struct GateLine: View {
    let text: String
    let k: CGFloat
    var lines: Int?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 5 * k) {
            Rectangle()
                .strokeBorder(theme.muted, lineWidth: k)
                .frame(width: 5.5 * k, height: 5.5 * k)
                .rotationEffect(.degrees(45))
                .alignmentGuide(.firstTextBaseline) { $0.height + 0.5 * k }
                .padding(.leading, 1.5 * k)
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
