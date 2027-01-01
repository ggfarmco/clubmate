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
        let shots = node.shots
        let pictures = SDUIShot.pictures(shots)
        let session = node.string("session") ?? ""
        if let store {
            ScrollView(.horizontal) {
                HStack(alignment: .top, spacing: 16) {
                    ForEach(Array(shots.enumerated()), id: \.offset) { group, shot in
                        let first = shots[..<group].reduce(0) { $0 + ($1.before == nil ? 1 : 2) }
                        let indices = first..<(first + (shot.before == nil ? 1 : 2))
                        VStack(alignment: .leading, spacing: 5) {
                            Text(shot.label.isEmpty ? " " : shot.label)
                                .font(.footnote)
                                .lineLimit(1)
                                .truncationMode(.tail)
                                .frame(width: ShotTile.labelWidth(indices.map { pictures[$0].image }), alignment: .leading)
                                .accessibilityHidden(true)
                            HStack(alignment: .top, spacing: ShotTile.gap) {
                                ForEach(indices, id: \.self) { index in
                                    ShotTile(picture: pictures[index], session: session, store: store) {
                                        openViewer?(.shots(pictures, index: index, session: session))
                                    }
                                }
                            }
                        }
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
    static let gap = 8.0

    static func width(_ aspect: Double) -> Double { height * min(max(aspect, 0.4), 3) }

    static func labelWidth(_ images: [ImageRef]) -> Double {
        max(images.reduce(-gap) { $0 + width($1.aspect ?? 1.6) + gap }, 160)
    }

    let picture: SDUIShot.Picture
    let session: String
    let store: SessionMedia
    let open: () -> Void
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        let image = LoadedImage(ref: picture.image, entry: "", session: session, store: store, side: Int((Self.height * displayScale).rounded(.up)))
        let decoded = image.decoded
        let aspect = picture.image.aspect ?? decoded.map { Double($0.size.width / max($0.size.height, 1)) } ?? 1.6
        let width = Self.width(aspect)
        Button(action: open) {
            VStack(alignment: .leading, spacing: 5) {
                Color.surface2
                    .overlay(alignment: .top) { thumbnail(image, decoded) }
                    .frame(width: width, height: Self.height)
                    .clipShape(.rect(cornerRadius: 10))
                    .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(Color.border, lineWidth: 1 / displayScale) }
                if let side = picture.side {
                    Text(side.rawValue)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                }
            }
            .contentShape(.rect)
        }
        .buttonStyle(ImageTilePressStyle())
        .accessibilityLabel(picture.name)
        .accessibilityHint("Opens the screenshot")
        .accessibilityIdentifier("shot")
        .onScrollVisibilityChange(threshold: 0.01) { image.show($0) }
    }

    @ViewBuilder
    private func thumbnail(_ image: LoadedImage, _ decoded: UIImage?) -> some View {
        if let decoded {
            Image(uiImage: decoded)
                .resizable()
                .scaledToFill()
        } else if let absence = image.absence {
            ImageAbsence(words: absence)
        } else {
            ProgressView()
                .frame(height: Self.height)
        }
    }
}

struct ShotsScreen: View {
    let pictures: [SDUIShot.Picture]
    let session: String
    let store: SessionMedia
    @State private var index: Int
    @Environment(\.dismiss) private var dismiss

    init(pictures: [SDUIShot.Picture], index: Int, session: String, store: SessionMedia) {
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
            } else if let absence = image.absence {
                ImageAbsence(words: absence)
            } else {
                ProgressView()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .onAppear { image.show(true) }
        .onDisappear { image.show(false) }
    }
}
