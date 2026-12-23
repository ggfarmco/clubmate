import SwiftUI
import UIKit

import ClubmateDocument
import CompanionKit

struct ShotsNode: View {
    let node: SDUINode
    @Environment(\.sduiInset) private var inset
    @Environment(\.imageStore) private var store
    @Environment(\.openViewer) private var openViewer
    @Environment(\.horizontalSizeClass) private var sizeClass

    var body: some View {
        let pictures = SDUIShot.pictures(node.shots)
        let session = node.string("session") ?? ""
        if let store {
            ScrollView(.horizontal) {
                HStack(alignment: .top, spacing: 8) {
                    ForEach(Array(pictures.enumerated()), id: \.offset) { index, picture in
                        ShotTile(picture: picture, session: session, store: store) {
                            openViewer?(.shots(pictures, index: index, session: session))
                        }
                        .padding(.leading, index > 0 && picture.side != .after ? 8 : 0)
                    }
                }
            }
            .scrollIndicators(.hidden)
            .scrollClipDisabled(sizeClass == .compact)
            .padding(.horizontal, inset)
        }
    }
}

private struct ShotTile: View {
    static let height = 104.0

    let picture: SDUIShot.Picture
    let session: String
    let store: AgentsStore
    let open: () -> Void
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        let image = LoadedImage(ref: picture.image, entry: "", session: session, store: store, side: Int((Self.height * displayScale).rounded(.up)))
        let decoded = image.decoded
        let aspect = picture.image.aspect ?? decoded.map { Double($0.size.width / max($0.size.height, 1)) } ?? 1.6
        let width = Self.height * min(max(aspect, 0.4), 3)
        Button(action: open) {
            VStack(alignment: .leading, spacing: 5) {
                caption
                    .frame(width: width, alignment: .leading)
                Color.surface2
                    .overlay(alignment: .top) { thumbnail(image, decoded) }
                    .frame(width: width, height: Self.height)
                    .clipShape(.rect(cornerRadius: 10))
                    .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(Color.border, lineWidth: 1 / displayScale) }
            }
            .contentShape(.rect)
        }
        .buttonStyle(ImageTilePressStyle())
        .accessibilityLabel(picture.name)
        .accessibilityHint("Opens the screenshot")
        .accessibilityIdentifier("shot")
        .onScrollVisibilityChange(threshold: 0.01) { image.show($0) }
    }

    private var caption: some View {
        HStack(spacing: 0) {
            if picture.side != .after {
                Text(picture.label)
                    .truncationMode(.tail)
            }
            if let side = picture.side {
                Text(side == .before && !picture.label.isEmpty ? " · " + side.rawValue : side.rawValue)
                    .foregroundStyle(Color.captionInk)
                    .fixedSize()
            }
        }
        .font(.footnote)
        .lineLimit(1)
    }

    @ViewBuilder
    private func thumbnail(_ image: LoadedImage, _ decoded: UIImage?) -> some View {
        if let decoded {
            Image(uiImage: decoded)
                .resizable()
                .scaledToFill()
        } else if image.missing {
            ImageMissing()
        } else {
            ProgressView()
                .frame(height: Self.height)
        }
    }
}

struct ShotsScreen: View {
    let pictures: [SDUIShot.Picture]
    let session: String
    let store: AgentsStore
    @State private var index: Int
    @Environment(\.dismiss) private var dismiss

    init(pictures: [SDUIShot.Picture], index: Int, session: String, store: AgentsStore) {
        self.pictures = pictures
        self.session = session
        self.store = store
        _index = State(initialValue: index)
    }

    var body: some View {
        let picture = pictures[index]
        NavigationStack {
            TabView(selection: $index) {
                ForEach(Array(pictures.enumerated()), id: \.offset) { index, picture in
                    ShotPage(image: LoadedImage(ref: picture.image, entry: "", session: session, store: store))
                        .tag(index)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .never))
            .background(Color.plainGround)
            .safeAreaInset(edge: .bottom) {
                sides(picture)
                    .frame(height: 60)
            }
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close", systemImage: "xmark") { dismiss() }
                        .keyboardShortcut(.cancelAction)
                }
                ToolbarItem(placement: .principal) {
                    VStack(spacing: 1) {
                        Text(picture.label.isEmpty ? "Screenshot" : picture.label)
                            .font(.headline)
                        if pictures.count > 1 {
                            Text("\(index + 1) of \(pictures.count)")
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                        }
                    }
                    .lineLimit(1)
                }
            }
            .background {
                Group {
                    Button("Previous Screenshot") { step(-1) }.keyboardShortcut(.leftArrow, modifiers: [])
                    Button("Next Screenshot") { step(1) }.keyboardShortcut(.rightArrow, modifiers: [])
                }
                .opacity(0)
                .accessibilityHidden(true)
            }
        }
    }

    @ViewBuilder
    private func sides(_ picture: SDUIShot.Picture) -> some View {
        if let side = picture.side, let other = picture.other {
            Picker("Before or After", selection: Binding(get: { side }, set: { if $0 != side { index = other } })) {
                Text("Before").tag(SDUIShot.Side.before)
                Text("After").tag(SDUIShot.Side.after)
            }
            .pickerStyle(.segmented)
            .frame(width: 166)
        }
    }

    private func step(_ by: Int) {
        index = (index + by + pictures.count) % pictures.count
    }
}

private struct ShotPage: View {
    let image: LoadedImage

    var body: some View {
        Group {
            if let decoded = image.decoded, let cg = decoded.cgImage {
                ZoomableImage(image: cg, scale: decoded.scale)
            } else if image.missing {
                ImageMissing()
            } else {
                ProgressView()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task(id: image.key) { await image.load() }
    }
}
