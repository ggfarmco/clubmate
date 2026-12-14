import SwiftUI

import ClubmateKit

struct AppWindowRoot: View {
    let app: AppModel
    @Binding var windowID: String?

    private let gallery = CommandLine.arguments.contains("--sdui-gallery")

    #if DEBUG
    private let devicesPreview = DevicesPreview.state
    #endif

    var body: some View {
        content
            .environment(app)
            .environment(app.windows)
            .environment(app.actions)
            .modifier(SettingsTheme(settings: app.settings))
    }

    @ViewBuilder
    private var content: some View {
        if gallery {
            GalleryView().eventBanner()
        } else if let state = previewState {
            preview(state)
        } else {
            WorkspaceWindow(windowID: $windowID)
        }
    }

    #if DEBUG
    private var previewState: String? { devicesPreview }

    private func preview(_ state: String) -> some View {
        DevicesPreviewView(state: state)
    }
    #else
    private var previewState: String? { nil }

    private func preview(_ state: String) -> some View {
        EmptyView()
    }
    #endif
}
