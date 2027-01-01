import SwiftUI
import UIKit

import ClubmateDocument
import ClubmateShared
import CompanionKit

extension EnvironmentValues {
    @Entry var imageStore: SessionMedia? = nil
    @Entry var imageSession = ""
    @Entry var openImage: Opener? = nil
}

@MainActor
private enum DecodedImages {
    static let cache = {
        let cache = NSCache<NSString, UIImage>()
        cache.countLimit = 64
        cache.totalCostLimit = 256 << 20
        return cache
    }()

    static func image(_ data: Data, key: String) -> UIImage? {
        if let cached = cache.object(forKey: key as NSString) { return cached }
        guard let decoded = UIImage(data: data) else { return nil }
        let image = decoded.imageOrientation == .up ? decoded : upright(decoded)
        cache.setObject(image, forKey: key as NSString, cost: Int(image.size.width * image.scale * image.size.height * image.scale) * 4)
        return image
    }

    private static func upright(_ image: UIImage) -> UIImage {
        let format = UIGraphicsImageRendererFormat()
        format.scale = image.scale
        return UIGraphicsImageRenderer(size: image.size, format: format).image { _ in image.draw(at: .zero) }
    }
}

struct LoadedImage {
    let ref: ImageRef
    let entry: String
    let session: String
    let store: SessionMedia
    var side: Int?

    var key: String { SessionMedia.imageKey(ref.path, entry: entry, in: session, side: side) }

    @MainActor
    var state: TranscriptImage? { store.image(ref.path, entry: entry, in: session, side: side) }

    @MainActor
    var decoded: UIImage? {
        guard case .loaded(let data) = state else { return nil }
        return DecodedImages.image(data, key: key)
    }

    @MainActor
    var absence: String? {
        switch state {
        case .missing: Self.notFound
        case .unread: "Image not loaded"
        case .loaded: decoded == nil ? Self.notFound : nil
        case .loading, nil: nil
        }
    }

    private static let notFound = "Image not found"

    func load() async {
        await store.loadImage(ref.path, entry: entry, in: session, side: side)
    }

    @MainActor
    func show(_ shown: Bool) {
        store.showImage(ref.path, entry: entry, in: session, side: side, shown: shown)
        if shown { Task { await load() } }
    }
}

struct ImageTiles: View {
    let images: [ImageRef]
    let entry: String
    let session: String
    let store: SessionMedia
    var named = true
    let open: (ImageRef) -> Void
    @State private var width = 0.0
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        FlowLayout(spacing: 8, hugs: !named) {
            ForEach(images) { ref in
                ImageTile(image: LoadedImage(ref: ref, entry: entry, session: session, store: store, side: ImageTile.side(displayScale)), maxWidth: width, named: named) { open(ref) }
            }
        }
        .frame(maxWidth: .infinity, alignment: named ? .leading : .trailing)
        .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
    }
}

struct SentImageTiles: View {
    let images: [UIImage]
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        FlowLayout(spacing: 8, hugs: true) {
            ForEach(Array(images.enumerated()), id: \.offset) { _, image in
                Color.clear
                    .overlay(alignment: .top) {
                        Image(uiImage: image)
                            .resizable()
                            .scaledToFill()
                    }
                    .frame(width: ImageTile.width(image.size.width / max(image.size.height, 1)), height: ImageTile.height)
                    .clipShape(.rect(cornerRadius: 12))
                    .overlay { RoundedRectangle(cornerRadius: 12).strokeBorder(Color.border, lineWidth: 1 / displayScale) }
                    .accessibilityElement()
                    .accessibilityLabel("Image")
                    .accessibilityAddTraits(.isImage)
            }
        }
    }
}

struct ImageOpening<Content: View>: View {
    let images: [ImageRef]
    let entry: String
    @ViewBuilder let content: (SessionMedia?, @escaping (ImageRef) -> Void) -> Content
    @Environment(\.imageStore) private var imageStore
    @Environment(\.imageSession) private var imageSession
    @Environment(\.openViewer) private var openViewer
    @State private var shown: ImageRef?

    var body: some View {
        let store = imageSession.isEmpty || images.isEmpty ? nil : imageStore
        content(store, show)
            .fullScreenCover(item: $shown) { ref in
                if let store {
                    ModalZoom { ImageScreen(ref: ref, entry: entry, session: imageSession, store: store) }
                }
            }
    }

    private func show(_ ref: ImageRef) {
        if let openViewer {
            openViewer(.image(ref, entry: entry, session: imageSession))
        } else {
            shown = ref
        }
    }
}

struct ImageTile: View {
    static let height = 112.0

    static func width(_ aspect: Double) -> Double {
        height * min(max(aspect, 1), 2)
    }

    static func side(_ scale: Double) -> Int {
        Int((height * scale).rounded(.up))
    }

    let image: LoadedImage
    let maxWidth: Double
    let named: Bool
    let open: () -> Void
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        let decoded = image.decoded
        let aspect = image.ref.aspect ?? decoded.map { Double($0.size.width / max($0.size.height, 1)) } ?? 4.0 / 3.0
        let width = min(Self.width(aspect), maxWidth > 0 ? maxWidth : .infinity)
        Button(action: open) {
            VStack(alignment: .leading, spacing: 6) {
                Color.surface2
                    .overlay { thumbnail(decoded, fits: decoded.map { $0.size.width <= width && $0.size.height <= Self.height } ?? false) }
                    .frame(width: width, height: Self.height)
                    .clipShape(.rect(cornerRadius: 12))
                    .overlay { RoundedRectangle(cornerRadius: 12).strokeBorder(Color.border, lineWidth: 1 / displayScale) }
                if named {
                    Text(image.ref.name)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .frame(width: width, alignment: .leading)
                }
            }
            .contentShape(.rect)
        }
        .buttonStyle(ImageTilePressStyle())
        .accessibilityLabel(named ? image.ref.name : "Image")
        .accessibilityHint("Opens the image")
        .onScrollVisibilityChange(threshold: 0.01) { image.show($0) }
    }

    @ViewBuilder
    private func thumbnail(_ decoded: UIImage?, fits: Bool) -> some View {
        if let decoded, fits {
            Image(uiImage: decoded)
        } else if let decoded {
            Color.clear.overlay(alignment: .top) {
                Image(uiImage: decoded)
                    .resizable()
                    .scaledToFill()
            }
        } else if let absence = image.absence {
            ImageAbsence(words: absence)
        } else {
            ProgressView()
        }
    }
}

struct ImageTilePressStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .opacity(configuration.isPressed ? 0.6 : 1)
    }
}

struct ImageAbsence: View {
    let words: String

    var body: some View {
        VStack(spacing: 6) {
            Image(systemName: "photo")
                .font(.title3)
            Text(words)
                .font(.footnote)
                .lineLimit(2)
                .multilineTextAlignment(.center)
        }
        .foregroundStyle(Color.captionInk)
        .padding(8)
    }
}

struct ImageScreen: View {
    let ref: ImageRef
    let entry: String
    let session: String
    let store: SessionMedia
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        let image = LoadedImage(ref: ref, entry: entry, session: session, store: store)
        let thumb = LoadedImage(ref: ref, entry: entry, session: session, store: store, side: ImageTile.side(displayScale))
        ZoomScreen(title: ref.name) {
            if let decoded = image.decoded, let cg = decoded.cgImage {
                ZoomableImage(image: cg, scale: decoded.scale)
            } else if let absence = image.absence {
                ImageAbsence(words: absence)
            } else if let preview = thumb.decoded {
                Image(uiImage: preview)
                    .resizable()
                    .scaledToFit()
                    .overlay { ProgressView() }
            } else {
                ProgressView()
            }
        }
        .onAppear { image.show(true) }
        .onDisappear { image.show(false) }
    }
}

struct ZoomScreen<Content: View>: View {
    let title: String
    @ViewBuilder let content: Content
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        content
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.plainGround)
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .background {
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                    .opacity(0)
                    .accessibilityHidden(true)
            }
    }
}

struct ModalZoom<Content: View>: View {
    @ViewBuilder let content: Content
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            content
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { dismiss() }
                    }
                }
        }
    }
}

enum TranscriptViewer: Hashable {
    case diagram(String)
    case image(ImageRef, entry: String, session: String)
    case shots([SDUIShot.Picture], index: Int, session: String)

    var covers: Bool {
        if case .shots = self { true } else { false }
    }
}

extension TranscriptViewer: Identifiable {
    var id: Self { self }
}

struct ViewerOpener: Equatable {
    let key: String
    let run: @MainActor (TranscriptViewer) -> Void

    @MainActor func callAsFunction(_ viewer: TranscriptViewer) {
        run(viewer)
    }

    static func == (a: Self, b: Self) -> Bool {
        a.key == b.key
    }
}

extension EnvironmentValues {
    @Entry var openViewer: ViewerOpener?
}

struct TranscriptViewers: ViewModifier {
    let key: String
    let enabled: Bool
    let store: SessionMedia?
    @State private var shown: TranscriptViewer?

    @ViewBuilder
    func body(content: Content) -> some View {
        if enabled {
            pushing(content)
        } else {
            content.environment(\.openViewer, nil)
        }
    }

    private func pushing(_ content: Content) -> some View {
        content
            .environment(\.openViewer, ViewerOpener(key: key) { shown = $0 })
            .fullScreenCover(item: shown(covers: true)) { viewer in
                if case .shots(let pictures, let index, let session) = viewer, let store {
                    ShotsScreen(pictures: pictures, index: index, session: session, store: store)
                }
            }
            .navigationDestination(item: shown(covers: false)) { viewer in
                switch viewer {
                case .diagram(let source):
                    MermaidScreen(source: source)
                case .image(let ref, let entry, let session):
                    if let store {
                        ImageScreen(ref: ref, entry: entry, session: session, store: store)
                    }
                case .shots:
                    EmptyView()
                }
            }
    }

    private func shown(covers: Bool) -> Binding<TranscriptViewer?> {
        Binding(get: { shown?.covers == covers ? shown : nil }, set: { next in
            if next != nil || shown?.covers == covers { shown = next }
        })
    }
}

extension View {
    func transcriptViewers(key: String, enabled: Bool = true, store: SessionMedia?) -> some View {
        modifier(TranscriptViewers(key: key, enabled: enabled, store: store))
    }
}

struct FigureScreen: View {
    let figure: DocumentFigure
    @State private var request: ZoomRequest?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Group {
            if let image = figure.image {
                ZoomableImage(image: image, scale: figure.scale, request: request)
                    .accessibilityIdentifier("figure.image")
                    .overlay(alignment: .bottom) { controls }
            } else if figure.failed {
                ContentUnavailableView("Can't Show the Figure", systemImage: "photo")
            } else {
                ProgressView()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color.plainGround)
        .navigationTitle(figure.title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let comment = figure.comment {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Comment", systemImage: "text.bubble") {
                        dismiss()
                        comment()
                    }
                    .keyboardShortcut("c", modifiers: [])
                    .accessibilityIdentifier("figure.comment")
                }
            }
        }
        .background {
            Button("Close") { dismiss() }
                .keyboardShortcut(.cancelAction)
                .opacity(0)
                .accessibilityHidden(true)
        }
    }

    private var controls: some View {
        HStack(spacing: 0) {
            control("Zoom Out", "minus", key: "-", .zoomOut)
            control("Zoom In", "plus", key: "=", .zoomIn)
            Button { request = ZoomRequest(.fit) } label: {
                Label("Fit", systemImage: "arrow.down.right.and.arrow.up.left")
                    .padding(.horizontal, 12)
                    .frame(minHeight: 44)
                    .contentShape(.capsule)
            }
            .keyboardShortcut("0", modifiers: [])
        }
        .buttonStyle(.plain)
        .font(.body.weight(.medium))
        .padding(.horizontal, 4)
        .glassEffect(.regular, in: .capsule)
        .padding(.bottom, 12)
    }

    private func control(_ title: String, _ symbol: String, key: KeyEquivalent, _ action: ZoomAction) -> some View {
        Button { request = ZoomRequest(action) } label: {
            Image(systemName: symbol)
                .frame(width: 44, height: 44)
                .contentShape(.circle)
        }
        .keyboardShortcut(key, modifiers: [])
        .accessibilityLabel(title)
    }
}
