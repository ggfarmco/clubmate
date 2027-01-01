import SwiftUI

/// Keeps the title of a phone's bar between the buttons. After a back swipe that was let go, iOS lays the bar out again and gives the title its ideal width, over the buttons. So the title never asks for more than the room it got before. While a page opens or closes, the bar holds both pages and squeezes the title to any width, so only the width of a bar at rest counts.
struct BarTitleRoom: ViewModifier {
    private struct Room: Equatable {
        let place: [AnyHashable]
        let width: CGFloat
    }

    /// What else the room depends on, such as the buttons beside the title.
    var beside: [AnyHashable] = []
    @State private var room: Room?
    @State private var width: CGFloat = 0
    @State private var asked = Asked()
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.verticalSizeClass) private var height

    private var place: [AnyHashable] { beside + [sizeClass, height] }

    private var limit: CGFloat {
        guard !PadLayout.on(sizeClass), let room, room.place == place else { return .infinity }
        return room.width
    }

    private static var moves: Bool {
        func moves(_ controller: UIViewController) -> Bool {
            if let stack = controller as? UINavigationController, stack.transitionCoordinator != nil { return true }
            return (controller.children + [controller.presentedViewController].compactMap(\.self)).contains(where: moves)
        }
        return UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow?.rootViewController }.contains(where: moves)
    }

    func body(content: Content) -> some View {
        Fit(limit: limit, asked: asked) { content }
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
            .task(id: Room(place: place, width: width)) {
                repeat {
                    guard (try? await Task.sleep(for: .milliseconds(300))) != nil else { return }
                } while Self.moves
                if width > 0, width < min(limit, asked.width) { room = Room(place: place, width: width) }
            }
    }

    private final class Asked {
        var width: CGFloat = 0
    }

    private struct Fit: Layout {
        let limit: CGFloat
        let asked: Asked

        private func ideal(_ subviews: Subviews) -> CGFloat { subviews.first?.sizeThatFits(.unspecified).width ?? 0 }

        func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
            let width = min(proposal.width ?? ideal(subviews), limit)
            return subviews.first?.sizeThatFits(ProposedViewSize(width: width, height: proposal.height)) ?? .zero
        }

        func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
            asked.width = ideal(subviews)
            subviews.first?.place(at: CGPoint(x: bounds.midX, y: bounds.midY), anchor: .center, proposal: ProposedViewSize(bounds.size))
        }
    }
}
