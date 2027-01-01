import SwiftUI
import UIKit

import ClubmateClient
import ClubmateShared
import CompanionKit

/// After a screenshot of this app, offers to send the picture to a new session. It has a window of its own, so it also shows over a sheet.
struct ScreenshotOfferHost: ViewModifier {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(ClientHost.self) private var host
    @Environment(PairingFlow.self) private var pairing
    @Environment(VoiceSession.self) private var voice
    @Environment(VoiceMode.self) private var mode
    @Environment(DemoMode.self) private var demo: DemoMode?
    @Environment(\.demoMode) private var demoMode
    /// One for the app: each window of the iPad hears of the same screenshot.
    private var offer: ScreenshotOffer { .shared }

    func body(content: Content) -> some View {
        content.onReceive(NotificationCenter.default.publisher(for: UIApplication.userDidTakeScreenshotNotification)) { _ in
            guard !demoMode else { return }
            offer.took(target) { shot in
                ScreenshotOfferView(offer: offer, shot: shot)
                    .environment(model)
                    .environment(navigation)
                    .environment(host)
                    .environment(pairing)
                    .environment(voice)
                    .environment(mode)
                    .environment(demo)
            }
        }
    }

    /// The workspace in use when it has a checkout of Clubmate, else another one of the same computer, else of any.
    private var target: ScreenshotOffer.Target? {
        let current = navigation.workspaceKey
        let computers = model.computers.map(\.id).filter { $0 == current?.computer } + model.computers.map(\.id).filter { $0 != current?.computer }
        for computer in computers {
            guard let connection = model.connection(computer), connection.canWrite else { continue }
            let listed = connection.workspaces
            for workspace in listed.filter({ $0.id == current?.workspace }) + listed.filter({ $0.id != current?.workspace }) {
                guard let folder = ClubmateCheckout.folder(in: workspace.folders?.map(\.path) ?? []),
                      PluginContext(model: model, connection: connection, navigation: navigation, workspace: workspace.id).offers(AgentCommand.new) else { continue }
                return ScreenshotOffer.Target(key: WorkspaceKey(computer: computer, workspace: workspace.id), folder: folder)
            }
        }
        return nil
    }
}

@MainActor
@Observable
final class ScreenshotOffer {
    static let shared = ScreenshotOffer()

    struct Target: Hashable {
        let key: WorkspaceKey
        let folder: String
    }

    struct Shot: Identifiable {
        let id = UUID()
        let image: UIImage
        let target: Target
    }

    private(set) var banner = false
    var form = false { didSet { if oldValue, !form { close() } } }
    @ObservationIgnored private var window: OfferWindow?
    @ObservationIgnored private var expiry: Task<Void, Never>?

    private static let stays = Duration.seconds(12)

    func took(_ target: Target?, view: (Shot) -> some View) {
        guard let target, !form, let scene = UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).first(where: { $0.activationState == .foregroundActive }),
              let shown = scene.keyWindow else { return }
        let image = UIGraphicsImageRenderer(bounds: shown.bounds).image { _ in shown.drawHierarchy(in: shown.bounds, afterScreenUpdates: false) }
        close()
        let window = OfferWindow(windowScene: scene)
        window.windowLevel = .normal + 1
        window.backgroundColor = .clear
        window.overrideUserInterfaceStyle = shown.overrideUserInterfaceStyle
        let root = UIHostingController(rootView: view(Shot(image: image, target: target)))
        root.view.backgroundColor = .clear
        window.rootViewController = root
        window.isHidden = false
        self.window = window
        banner = true
        expiry = Task { [weak self] in
            guard (try? await Task.sleep(for: Self.stays)) != nil, let self, !form else { return }
            close()
        }
    }

    func place(_ frame: CGRect) { window?.banner = frame }

    func open() {
        expiry?.cancel()
        banner = false
        form = true
    }

    func close() {
        expiry?.cancel()
        banner = false
        window?.isHidden = true
        window = nil
    }
}

/// Only the banner, or the form when it is open, takes touches.
private final class OfferWindow: UIWindow {
    var banner = CGRect.zero

    override func point(inside point: CGPoint, with event: UIKit.UIEvent?) -> Bool {
        rootViewController?.presentedViewController != nil || banner.contains(point)
    }
}

private struct ScreenshotOfferView: View {
    let offer: ScreenshotOffer
    let shot: ScreenshotOffer.Shot
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(ClientHost.self) private var host

    var body: some View {
        @Bindable var offer = offer
        VStack {
            if offer.banner {
                banner
                    .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { offer.place($0) }
            }
            Spacer(minLength: 0)
        }
        .frame(maxWidth: 480)
        .padding(.horizontal, 12)
        .frame(maxWidth: .infinity)
        .sheet(isPresented: $offer.form) { form }
    }

    private var banner: some View {
        HStack(spacing: 0) {
            Button {
                offer.open()
                Task { await attach() }
            } label: {
                HStack(spacing: 12) {
                    Image(uiImage: shot.image)
                        .resizable()
                        .scaledToFill()
                        .frame(width: 32, height: 44)
                        .clipShape(.rect(cornerRadius: 6))
                        .overlay { RoundedRectangle(cornerRadius: 6).strokeBorder(Color.border, lineWidth: 1) }
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Send to a new session")
                            .font(.subheadline.weight(.semibold))
                        Text("Screenshot · \(place)")
                            .font(.subheadline)
                            .foregroundStyle(Color.captionInk)
                    }
                    .lineLimit(1)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.leading, 14)
                .padding(.vertical, 8)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("screenshotOffer")
            Button("Dismiss", systemImage: "xmark") { offer.close() }
                .labelStyle(.iconOnly)
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Color.captionInk)
                .frame(width: 44, height: 44)
                .contentShape(.rect)
                .accessibilityIdentifier("screenshotOffer.dismiss")
        }
        .background(Color.surface1, in: .rect(cornerRadius: 20))
        .overlay { RoundedRectangle(cornerRadius: 20).strokeBorder(Color.border, lineWidth: 1) }
    }

    private var place: String {
        model.connection(shot.target.key.computer)?.workspaces.first { $0.id == shot.target.key.workspace }?.name ?? "Clubmate"
    }

    private var params: [String: String] { ["root": shot.target.folder] }

    @ViewBuilder private var form: some View {
        if let connection = model.connection(shot.target.key.computer) {
            NavigationStack {
                ScreenDestination(context: PluginContext(model: model, connection: connection, navigation: navigation, workspace: shot.target.key.workspace),
                                  route: CompanionKit.ScreenRoute.newSession, params: params)
            }
            .environment(\.screenSheet, true)
            .environment(\.captures, true)
        }
    }

    /// What the form already holds stays: a second screenshot goes beside the first.
    private func attach() async {
        guard let jpeg = PhotoEncoder.jpeg(shot.image), let screens = host.screens(shot.target.key), let client = screens.client else { return }
        let ref = ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.newSession, params: params), page = client.open(ref)
        defer { client.close(ref) }
        for await (tree, status) in Observations({ (page.tree, page.status) }) {
            if let field = tree?.node("start") {
                let files = (try? field.props["draftFiles"]?.decode([ComposerAttachment].self)) ?? []
                if let value = try? JSONValue.encoding(files + [.photo(jpeg)]) { page.set(ScreenModel.composerFiles("start"), value) }
                return
            }
            if status != .loading { return }
        }
    }
}
