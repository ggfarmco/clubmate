import SwiftUI

import ClubmateKit

extension Theme {
    func diffSign(_ kind: DiffLine.Kind) -> String {
        switch kind {
        case .added: "+"
        case .removed: "−"
        default: " "
        }
    }

    func diffInk(_ kind: DiffLine.Kind) -> Color {
        switch kind {
        case .added: successInk
        case .removed: dangerInk
        default: faint
        }
    }

    func diffTint(_ kind: DiffLine.Kind) -> Color {
        switch kind {
        case .added: toneBg(successInk)
        case .removed: toneBg(dangerInk)
        default: .clear
        }
    }
}
