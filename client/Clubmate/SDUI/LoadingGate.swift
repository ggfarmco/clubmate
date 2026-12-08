import SwiftUI

import ClubmateKit

struct LoadingGate<Content: View>: View {
    let key: String
    let ready: Bool
    let probe: String
    @ViewBuilder let content: Content

    @State private var phase: LoadingPhase
    @State private var seen: String
    @State private var wake: Double?
    @State private var waited: String?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(key: String, ready: Bool, probe: String, @ViewBuilder content: () -> Content) {
        self.key = key
        self.ready = ready
        self.probe = probe
        self.content = content()
        _phase = State(initialValue: LoadingPhase(ready: ready, at: Self.now))
        _seen = State(initialValue: key)
    }

    private static var now: Double { ProcessInfo.processInfo.systemUptime }

    private var show: LoadingPhase.Show {
        if seen != key { return ready ? .content : .blank }
        if phase.show == .blank, ready { return .content }
        return phase.show
    }

    var body: some View {
        let show = show
        ZStack {
            switch show {
            case .content:
                content.overlay { FadeCover(on: waited == key && !reduceMotion) }
            case .spinner:
                ProgressView()
                    .controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .testNode(probe, role: "state", label: "loading")
            case .blank:
                Color.clear
            }
        }
        .onChange(of: key + (ready ? "+" : "-"), initial: true) { step() }
        .task(id: wake) {
            guard let wake else { return }
            try? await Task.sleep(for: .seconds(max(0, wake - Self.now)))
            guard !Task.isCancelled else { return }
            step()
        }
    }

    private func step() {
        if seen != key {
            seen = key
            phase.restart(ready: ready, at: Self.now)
        }
        if !ready, waited != key { waited = key }
        if ready, waited != nil, waited != key { waited = nil }
        var next = phase
        let deadline = next.update(ready: ready, at: Self.now)
        if next != phase { phase = next }
        if wake != deadline { wake = deadline }
    }
}

private struct FadeCover: View {
    let on: Bool

    @State private var gone = false
    @Environment(\.theme) private var theme

    var body: some View {
        if on, !gone {
            theme.background
                .allowsHitTesting(false)
                .transition(.opacity)
                .onAppear {
                    withAnimation(.easeOut(duration: LoadingPhase.fade)) { gone = true }
                }
        }
    }
}
