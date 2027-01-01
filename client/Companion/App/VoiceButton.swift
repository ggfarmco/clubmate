import SwiftUI

import CompanionKit

struct VoiceOverlay: View {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(VoiceSession.self) private var voice

    static let margin: CGFloat = 12
    static let panelWidth: CGFloat = 480

    var body: some View {
        let target = navigation.floatingMic(model, listening: voice.active) ? navigation.assistantTarget(model) : nil
        GeometryReader { proxy in
            let frame = proxy.frame(in: .global)
            let column = navigation.layout == .compact ? frame : navigation.voiceDock.map { $0.intersection(frame) } ?? frame
            let room = column.isNull ? frame.width : column.width
            let width = navigation.layout == .compact ? room - 2 * Self.margin : min(Self.panelWidth, room - 2 * Self.margin)
            let button = clearance(in: frame, across: VoiceButton.floating + 2 * Self.margin)
            let panel = max(target == nil ? button : button + VoiceButton.floating + 10, clearance(in: frame, across: .infinity))
            ZStack(alignment: .bottomLeading) {
                VoicePanel()
                    .frame(width: max(width, 0))
                    .padding(.leading, column.isNull ? 0 : column.minX - frame.minX)
                    .padding(.bottom, panel)
                if let target {
                    VoiceButton(size: VoiceButton.floating, online: model.connection(target.computer)?.link.state == .online)
                        .padding(.bottom, button)
                        .environment(\.computerWord, model.connection(target.computer)?.computer.word ?? "computer")
                }
            }
            .padding(.horizontal, Self.margin)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomLeading)
        }
        .animation(Motion.disclosure, value: voice.visible)
    }

    private func clearance(in frame: CGRect, across width: CGFloat) -> CGFloat {
        guard let dock = navigation.voiceDock, dock.minX < frame.minX + width, dock.minY < frame.maxY else { return 8 }
        return frame.maxY - dock.minY + 8
    }
}

struct ComposerMic: View {
    var into: String?

    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        if let target = into == nil ? navigation.assistantTarget(model) : navigation.voiceTarget(model) {
            VoiceButton(size: VoiceButton.inComposer, online: model.connection(target.computer)?.link.state == .online, into: into)
                .environment(\.computerWord, model.connection(target.computer)?.computer.word ?? "computer")
        }
    }
}

struct VoiceButton: View {
    @Environment(\.computerWord) private var computer
    static let floating: CGFloat = 50
    static let inComposer: CGFloat = 44
    static let inBar: CGFloat = 44
    static let hintFor = Duration.seconds(2)

    let size: CGFloat
    let online: Bool
    var into: String?
    var bar = false

    @Environment(VoiceSession.self) private var voice
    @State private var hint = 0

    var body: some View {
        Button { if !enabled { hint += 1 } } label: {
            Image(systemName: enabled ? (voice.active ? "mic.fill" : "mic") : "mic.slash")
                .font(size < Self.floating ? .body.weight(.semibold) : .title3.weight(.semibold))
                .foregroundStyle(voice.active ? Color.onAccent : enabled ? Color.primary : Color.captionInk)
                .frame(width: size, height: size)
                .background {
                    if voice.active {
                        Circle()
                            .fill(Color.accentColor)
                        Circle()
                            .stroke(Color.accentColor, lineWidth: 2)
                            .opacity(0.3 + 0.7 * voice.level)
                            .scaleEffect(1 + 0.2 * voice.level)
                            .animation(.easeOut(duration: 0.2), value: voice.level)
                    }
                }
                .glassEffect(voice.active || bar ? .identity : .regular.interactive(), in: .circle)
                .contentShape(.circle)
        }
        .buttonStyle(VoicePressStyle(
            press: { if enabled { voice.press(at: ProcessInfo.processInfo.systemUptime, into: into) } },
            release: { if enabled { voice.release(at: ProcessInfo.processInfo.systemUptime) } }
        ))
        .accessibilityLabel(voice.active ? "Stop listening" : enabled ? label : "\(label), \(computer) offline")
        .accessibilityAction { if enabled { voice.active ? voice.finish() : voice.begin(into: into) } }
        .overlay(alignment: bar ? .bottomTrailing : .bottomLeading) {
            if hint > 0 {
                Text(computer.capitalized + " offline")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .padding(.horizontal, 12)
                    .frame(minHeight: 32)
                    .glassEffect(.regular, in: .capsule)
                    .fixedSize()
                    .padding(.bottom, bar ? -(size + 8 + 32) : size + 8)
                    .transition(.opacity)
                    .accessibilityHidden(true)
            }
        }
        .task(id: hint) {
            guard hint > 0 else { return }
            try? await Task.sleep(for: Self.hintFor)
            withAnimation { hint = 0 }
        }
        .sensoryFeedback(.start, trigger: voice.active) { _, active in active }
        .sensoryFeedback(.warning, trigger: hint) { _, count in count > 0 }
    }

    private var label: String {
        into == nil ? "Talk to Clubmate" : "Dictate"
    }

    private var enabled: Bool {
        online || voice.active
    }
}

private struct VoiceDock: ViewModifier {
    let active: Bool

    @Environment(AppNavigation.self) private var navigation
    @State private var id = UUID()
    @State private var frame: CGRect?

    func body(content: Content) -> some View {
        content
            .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { frame in
                self.frame = frame
                if active { navigation.dock(id, at: frame) }
            }
            .onChange(of: active) { _, active in
                if active, let frame {
                    navigation.dock(id, at: frame)
                } else {
                    navigation.undock(id)
                }
            }
            .onDisappear {
                navigation.undock(id)
            }
    }
}

extension View {
    func voiceDock(active: Bool = true) -> some View {
        modifier(VoiceDock(active: active))
    }
}

private struct VoicePressStyle: ButtonStyle {
    let press: () -> Void
    let release: () -> Void

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .onChange(of: configuration.isPressed) { _, pressed in
                pressed ? press() : release()
            }
    }
}

extension AppNavigation {
    func floatingMic(_ model: CompanionModel, listening: Bool) -> Bool {
        (listening || !typing) && path.last?.destination.floatsMic == true && assistantTarget(model) != nil
    }

    /// The target of a mic outside a text field; none while the Mac has Dictation only on.
    func assistantTarget(_ model: CompanionModel) -> VoiceTarget? {
        guard let target = voiceTarget(model), model.connection(target.computer)?.assistantAvailable == true else { return nil }
        return target
    }

    func voiceTarget(_ model: CompanionModel) -> VoiceTarget? {
        let item = shownPlugin
        let single = model.computers.count == 1 ? model.computers.first?.id : nil
        let opened = path.last?.workspace
        guard let computer = opened?.computer ?? item?.computer ?? single,
              let connection = model.connection(computer), connection.voiceAvailable else { return nil }
        let workspace = opened?.workspace ?? workspace(for: connection)?.id
        guard workspace != nil || connection.link.state != .online else { return nil }
        let detailShown = layout != .compact || !path.isEmpty
        return .phone(computer: computer, workspace: workspace ?? "", plugin: item?.plugin, detail: item != nil && detailShown && !GraphRun.isRun(shownDetail ?? "") ? shownDetail : nil, page: shownPage)
    }

    private var shownPlugin: SidebarItem? {
        computer.map { SidebarItem(computer: $0, plugin: CompanionPlugins.plugin(for: tab)?.id ?? AgentsPluginInfo.id) }
    }

    private var shownPage: ScreenPlace? {
        guard let top = path.last else { return listTab.route.map { ScreenPlace(route: $0, params: [:]) } }
        return turned(top, tab: listTab) ?? top.destination.place
    }

    private var shownDetail: String? {
        path.last.flatMap { Self.tag($0.destination) }
    }
}
