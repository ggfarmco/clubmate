import AppKit
import ImageIO
import SwiftUI

import ClubmateClient
import ClubmateKit
import ClubmateShared

struct MessageImages: View {
    let message: String
    let images: [ImageRef]
    var named = true

    @Environment(\.theme) private var theme

    var body: some View {
        FlowLayout(spacing: theme.spacing.m, hugs: !named) {
            ForEach(images) { image in
                ImageThumbnail(image: image, message: message, named: named) { ImageViewer.shared.open(message: message, path: image.path) }
            }
        }
        .frame(minWidth: 0, maxWidth: named ? .infinity : nil, alignment: .leading)
    }
}

private struct ImageThumbnail: View {
    let image: ImageRef
    let message: String
    let named: Bool
    let open: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        PictureLoader(path: image.path, message: message) { shown in
            let height = theme.rowHeight * 4
            let width = Self.width(aspect: aspect(shown), height: height)
            ImageButton(image: image, message: message, open: open) { picture, hovering in
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    picture.frame(width: width, height: height)
                    if named {
                        Text(image.name)
                            .font(theme.uiSmall)
                            .foregroundStyle(hovering ? theme.text2 : theme.muted)
                            .lineLimit(1)
                            .truncationMode(.middle)
                            .frame(width: width, alignment: .leading)
                    }
                }
            }
            .help(named ? image.rel : "Open the image")
            .accessibilityLabel(named ? image.name : "Image")
        }
    }

    static func width(aspect: Double, height: CGFloat) -> CGFloat {
        height * min(max(aspect, 1), 2)
    }

    private func aspect(_ shown: TranscriptImage?) -> Double {
        if let aspect = image.aspect { return aspect }
        if case .image(let cg) = shown { return Double(cg.width) / Double(max(cg.height, 1)) }
        return 4.0 / 3.0
    }
}

/// Gives the picture of a path, from this disk or from the computer of the page, and nil while it loads.
struct PictureLoader<Content: View>: View {
    let path: String
    let message: String
    @ViewBuilder let content: (TranscriptImage?) -> Content

    private struct Ask: Equatable {
        let key: String
        let live: Bool
    }

    @State private var loaded: (key: String, image: TranscriptImage)?
    @Environment(\.chatScreen) private var screen

    var body: some View {
        let far = screen.flatMap { $0.isLocal ? nil : $0 }
        let address = PictureAddress(path: path, item: message, page: far?.key(""))
        let key = address.key
        let live = far.map { $0.model.status == .live } ?? true
        content(TranscriptImages.shared.cached(key) ?? loaded.flatMap { $0.key == key ? $0.image : nil })
            .task(id: Ask(key: key, live: live)) {
                guard live else {
                    loaded = (key, .unread)
                    return
                }
                if loaded?.image.absence != nil { loaded = nil }
                let image = await TranscriptImages.shared.image(address) { [far] blob in
                    guard let far else { throw ChannelError.notSent }
                    return try await far.client.blob(blob, of: far.model.ref).data
                }
                if !Task.isCancelled { loaded = (key, image) }
            }
    }
}

struct ImagePicture: View {
    let image: ImageRef
    let message: String
    let hovering: Bool
    let focused: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        PictureLoader(path: image.path, message: message) { framed($0) }
    }

    private func framed(_ shown: TranscriptImage?) -> some View {
        tile(shown)
            .clipShape(RoundedRectangle(cornerRadius: theme.radius.m))
            .overlay {
                RoundedRectangle(cornerRadius: theme.radius.m)
                    .strokeBorder(focused ? theme.accent : hovering ? theme.borderStrong : theme.border, lineWidth: focused ? theme.focusRing : 1)
            }
    }

    @ViewBuilder private func tile(_ shown: TranscriptImage?) -> some View {
        switch shown {
        case .image(let cg):
            Color.clear.overlay(alignment: .top) {
                Image(decorative: cg, scale: 1)
                    .resizable()
                    .scaledToFill()
            }
        case .missing, .unread: words(shown?.absence ?? "")
        case nil:
            ProgressView()
                .controlSize(.small)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(theme.surface2)
        }
    }

    private func words(_ text: String) -> some View {
        VStack(spacing: theme.spacing.xs) {
            Image(systemName: "photo")
                .font(theme.glyph)
            Text(text)
                .font(theme.uiSmall)
                .multilineTextAlignment(.center)
        }
        .foregroundStyle(theme.muted)
        .padding(theme.spacing.s)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(theme.surface2)
    }
}

struct ImageButton<Label: View>: View {
    let image: ImageRef
    let message: String
    let open: () -> Void
    @ViewBuilder let label: (ImagePicture, Bool) -> Label

    @State private var hovering = false
    @State private var keyboardFocus = false
    @FocusState private var focused: Bool

    var body: some View {
        Button(action: open) {
            label(ImagePicture(image: image, message: message, hovering: hovering, focused: keyboardFocus && focused), hovering)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(interactions: .activate)
        .focusEffectDisabled()
        .focused($focused)
        .onChange(of: focused) { _, now in
            keyboardFocus = now && !ButtonNodeView.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
        }
        .onKeyPress(keys: [.space, .return]) { _ in
            open()
            return .handled
        }
        .onHover { hovering = $0 }
        .accessibilityHint("Opens the image")
    }
}

extension View {
    func imageViewer(message: String, images: [ImageRef]) -> some View {
        sheet(item: ImageViewer.shared.binding(message: message)) { shown in
            ImageViewerSheet(message: message, path: shown.path, rel: images.first { $0.path == shown.path }?.rel, size: NSApp.keyWindow?.contentLayoutRect.size)
        }
    }
}

struct ImageViewerSheet: View {
    let message: String
    let path: String
    let rel: String?
    let size: CGSize?
    /// For a path that is no name for a person.
    var title: String?

    var body: some View {
        PictureLoader(path: path, message: message) { shown in
            let name = title ?? path.split(separator: "/").last.map(String.init) ?? path
            ZoomSheet(title: name, detail: rel.flatMap { $0 == name ? nil : $0 }, image: shown?.picture, missing: shown?.absence, scale: NSScreen.main?.backingScaleFactor ?? 2, size: size)
        }
    }
}

@MainActor @Observable final class ImageViewer {
    static let shared = ImageViewer()

    struct Shown: Identifiable, Equatable {
        let message: String
        let path: String

        var id: String { message + "#" + path }
    }

    var shown: Shown?

    func open(message: String, path: String) {
        shown = Shown(message: message, path: path)
    }

    func binding(message: String) -> Binding<Shown?> {
        Binding(
            get: { self.shown?.message == message ? self.shown : nil },
            set: { if $0 == nil, self.shown?.message == message { self.shown = nil } }
        )
    }
}

enum TranscriptImage: Sendable {
    case image(CGImage)
    case missing
    /// The other computer gave no answer. It is asked again when its page is live again.
    case unread

    var picture: CGImage? {
        if case .image(let cg) = self { cg } else { nil }
    }

    var absence: String? {
        switch self {
        case .image: nil
        case .missing: "Image not found"
        case .unread: "Image not loaded"
        }
    }
}

@MainActor final class TranscriptImages {
    static let shared = TranscriptImages()

    private final class Entry {
        let image: TranscriptImage
        init(_ image: TranscriptImage) { self.image = image }
    }

    nonisolated private static let maxPixels = 3200
    private let cache: NSCache<NSString, Entry> = {
        let cache = NSCache<NSString, Entry>()
        cache.totalCostLimit = 256 << 20
        return cache
    }()
    private var running: [String: Task<TranscriptImage, Never>] = [:]

    func cached(_ key: String) -> TranscriptImage? {
        cache.object(forKey: key as NSString)?.image
    }

    func image(_ address: PictureAddress, fetch: @escaping @MainActor (String) async throws -> Data) async -> TranscriptImage {
        let key = address.key
        if let hit = cached(key) { return hit }
        if let task = running[key] { return await task.value }
        let task = Task.detached(priority: .userInitiated) {
            guard let blob = address.blob else { return Self.decode(CGImageSourceCreateWithURL(URL(fileURLWithPath: address.path) as CFURL, nil)) }
            do {
                return Self.decode(CGImageSourceCreateWithData(try await fetch(blob) as CFData, nil))
            } catch ChannelError.refused(_, "gone", _) {
                return .missing
            } catch {
                return .unread
            }
        }
        running[key] = task
        let image = await task.value
        running[key] = nil
        // Only a picture of another computer that came is kept. The rest is asked again.
        if address.blob != nil, image.absence != nil { return image }
        let cost = if case .image(let cg) = image { cg.bytesPerRow * cg.height } else { 0 }
        cache.setObject(Entry(image), forKey: key as NSString, cost: cost)
        return image
    }

    nonisolated private static func decode(_ source: CGImageSource?) -> TranscriptImage {
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: maxPixels,
        ]
        guard let source, let image = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary) else { return .missing }
        return .image(image)
    }
}
