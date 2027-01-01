import SwiftUI

import ClubmateKit

/// The other computer that a workspace is on.
struct PlaceComputer: Equatable {
    static let separator = " · "

    let name: String
    let symbol: String
}

/// The name of a workspace with the computer that it is on. Each name is cut by itself, the longer one first, so both can be told.
struct PlaceName: View {
    let name: String
    let computer: PlaceComputer?
    /// Where the name itself is muted, the computer is not brighter than it.
    var quiet = false

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: 0) {
            Text(name)
                .truncationMode(computer == nil ? .label : .middle)
            if let computer {
                Text(PlaceComputer.separator)
                    .foregroundStyle(theme.muted)
                    .fixedSize()
                Text(computer.name)
                    .foregroundStyle(quiet ? theme.muted : theme.text2)
                    .truncationMode(.middle)
            }
        }
        .lineLimit(1)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(computer.map { "\(name), on \($0.name)" } ?? name)
    }
}

/// What kind of computer it is: the glyph that the iPhone and the iPad show beside its name.
struct ComputerGlyph: View {
    let computer: PlaceComputer
    var size: CGFloat
    var quiet = false

    @Environment(\.theme) private var theme

    var body: some View {
        Image(systemName: computer.symbol)
            .resizable()
            .aspectRatio(contentMode: .fit)
            .frame(width: size, height: size)
            .foregroundStyle(quiet ? theme.muted : theme.text2)
            .accessibilityHidden(true)
    }
}
