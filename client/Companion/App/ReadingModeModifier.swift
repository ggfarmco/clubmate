import SwiftUI

import ClubmateDocument
import CompanionKit

/// The reading of one page: the page tells how it scrolls, and the header reads if it is away.
@MainActor
@Observable
final class DocumentReading {
    private(set) var active = false
    private(set) var titled = false
    private(set) var progress = 0.0
    @ObservationIgnored fileprivate var pad = false
    @ObservationIgnored private var mode = ReadingMode()

    func scroll(_ scroll: DocumentScroll) {
        if pad, (scroll.offset >= PageHeaderColumn.titleEnd) != titled { titled.toggle() }
        moved(to: scroll.offset, by: scroll.delta, progress: scroll.progress, byHand: scroll.tracking)
    }

    fileprivate func moved(to offset: Double, by delta: Double, progress: Double, byHand: Bool) {
        guard byHand else { return }
        handle(.scrolled(offset: offset, delta: delta))
        if active { self.progress = progress }
    }

    func tap() { handle(.tappedText) }

    /// The header comes back: Esc, a new request, a new width of the page.
    func show() { handle(.escape) }

    fileprivate func assist(_ value: ReadingMode.Assistive) { handle(.accessibility(value)) }

    private func handle(_ input: ReadingMode.Input) {
        mode.handle(input)
        guard mode.active != active else { return }
        withAnimation(mode.active ? .easeOut(duration: 0.25) : .spring(response: 0.3, dampingFraction: 1)) { active = mode.active }
    }
}

extension EnvironmentValues {
    @Entry var documentReading: DocumentReading?
    @Entry var readingView = false
}

struct HidePageBar: PreferenceKey {
    static let defaultValue = false
    static func reduce(value: inout Bool, nextValue: () -> Bool) {
        let hidden = nextValue()
        value = value || hidden
    }
}

private struct ReadingModeModifier: ViewModifier {
    let reading: DocumentReading
    @State private var hideBar = false
    @State private var top: CGFloat = 0
    @Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
    @Environment(\.accessibilitySwitchControlEnabled) private var switchControl
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.readingView) private var readingView
    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    private var assistive: ReadingMode.Assistive {
        var assistive: ReadingMode.Assistive = []
        if voiceOver { assistive.insert(.voiceOver) }
        if switchControl { assistive.insert(.switchControl) }
        if reduceMotion { assistive.insert(.reduceMotion) }
        return assistive
    }

    func body(content: Content) -> some View {
        content
            .environment(\.documentReading, reading)
            .onPreferenceChange(HidePageBar.self) { hideBar = $0 }
            .toolbarVisibility(reading.active || readingView || hideBar ? .hidden : .automatic, for: .navigationBar)
            .overlay(alignment: .top) {
                if reading.active {
                    VStack(spacing: 0) {
                        Color.clear.frame(height: PadLayout.on(sizeClass) ? max(0, statusBar - top) : 58)
                        ReadingLine(reading: reading)
                    }
                    .ignoresSafeArea(edges: .top)
                    .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).minY } action: { top = $0 }
                }
            }
            .background {
                if reading.active {
                    Button("Leave Reading Mode", action: escape)
                        .keyboardShortcut(.cancelAction)
                        .opacity(0)
                        .accessibilityHidden(true)
                }
            }
            .onChange(of: PadLayout.on(sizeClass), initial: true) { _, pad in reading.pad = pad }
            .onChange(of: assistive, initial: true) { _, value in reading.assist(value) }
            .onChange(of: typeSize) { reading.show() }
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { _ in reading.show() }
            .onDisappear { reading.show() }
    }

    /// The first Esc ends the typing.
    private func escape() {
        if navigation?.typing == true {
            UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
        } else {
            reading.show()
        }
    }

    private var statusBar: CGFloat {
        UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.statusBarManager?.statusBarFrame.height }.max() ?? 24
    }
}

private struct ReadingLine: View {
    let reading: DocumentReading

    var body: some View {
        VStack(spacing: 0) {
            Rectangle()
                .fill(Color.faint)
                .frame(height: 2)
                .scaleEffect(x: reading.progress, anchor: .leading)
            Spacer(minLength: 0)
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
        .transition(.opacity)
    }
}

private struct ReadingScrollModifier: ViewModifier {
    private final class Hand {
        var moves = false
        /// The inset with the header at rest: without the header the page keeps its place, so the count goes on from there.
        var rest = 0.0
    }

    @State private var hand = Hand()
    @Environment(\.documentReading) private var reading

    func body(content: Content) -> some View {
        content
            .onScrollPhaseChange { _, phase in hand.moves = [.tracking, .interacting, .decelerating].contains(phase) }
            .onScrollGeometryChange(for: ReadingScroll.self) {
                ReadingScroll(y: $0.contentOffset.y, top: $0.contentInsets.top, bottom: $0.contentInsets.bottom, content: $0.contentSize.height, width: $0.containerSize.width, height: $0.containerSize.height)
            } action: { old, new in
                guard let reading else { return }
                if !reading.active { hand.rest = new.top }
                guard let delta = new.delta(from: old), delta != 0 else { return }
                reading.moved(to: new.offset + hand.rest - new.top, by: delta, progress: new.range > 0 ? new.offset / new.range : 0, byHand: hand.moves)
            }
            .simultaneousGesture(TapGesture().onEnded { reading?.tap() }, including: reading?.active == true ? .all : .subviews)
    }
}

extension View {
    /// The page can be read without its header. Its scroll view says how it moves with `readingScroll()`, a document by itself.
    func readingMode(_ reading: DocumentReading) -> some View {
        modifier(ReadingModeModifier(reading: reading))
    }

    @ViewBuilder
    func readingScroll(on: Bool = true) -> some View {
        if on { modifier(ReadingScrollModifier()) } else { self }
    }
}
