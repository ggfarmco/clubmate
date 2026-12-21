import Foundation
import SwiftUI

import ClubmateKit

struct GalleryView: View {
    private let tree = GalleryView.loadFixture()

    @Environment(\.theme) private var theme
    @Environment(AppModel.self) private var app
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        SDUIView(node: tree, slot: "gallery.main", workspaceID: "prj_0000000000000000", send: GalleryView.echo)
            .frame(minWidth: 1000, minHeight: 760)
            .background(theme.background)
            .graphStage()
            .task {
                if TestMode.current { app.launch(openWindow) }
            }
    }

    private static let echo: UIEventSink = { event in
        guard event.action != "fail" else {
            return .failure(.rpc(code: -32013, message: "gallery: simulated plugin error"))
        }
        return .success(.object(["action": .string(event.action), "value": event.value]))
    }

    private static func loadFixture() -> SDUINode {
        guard let url = Bundle.main.url(forResource: "GalleryFixture", withExtension: "json"),
              let data = try? Data(contentsOf: url),
              let node = try? JSONDecoder().decode(SDUINode.self, from: data)
        else {
            return SDUINode(type: "empty", props: ["text": .string("gallery fixture missing")])
        }
        guard let flag = CommandLine.arguments.firstIndex(of: "--sdui-gallery-only"), CommandLine.arguments.indices.contains(flag + 1) else { return node }
        let id = CommandLine.arguments[flag + 1]
        return node.first { $0.id == id } ?? node
    }
}

private extension SDUINode {
    func first(where match: (SDUINode) -> Bool) -> SDUINode? {
        if match(self) { return self }
        for child in children {
            if let found = child.first(where: match) { return found }
        }
        return nil
    }
}
