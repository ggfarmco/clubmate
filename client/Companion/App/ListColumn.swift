import SwiftUI

import ClubmateShared
import CompanionKit

enum ListColumn {
    static let width = ColumnStep.Room.list
}

extension EnvironmentValues {
    @Entry var rowFaintInk = Color.rowFaint
}

/// The column of a wide window has grounds of its own. A list in a sheet stands on the ground of the sheet.
@MainActor
private func isColumn(_ navigation: AppNavigation?, inSheet: Bool) -> Bool {
    !inSheet && (navigation?.layout ?? .compact) != .compact
}

struct ColumnList: ViewModifier {
    @Environment(AppNavigation.self) private var navigation: AppNavigation?
    @Environment(\.screenSheet) private var isSheet

    func body(content: Content) -> some View {
        let wide = isColumn(navigation, inSheet: isSheet)
        content
            .listStyle(.insetGrouped)
            .scrollContentBackground(.hidden)
            .background(wide ? Color.listGround : Color.ground)
    }
}

struct ColumnRow: ViewModifier {
    let selected: Bool
    let always: Bool
    let ring: Bool
    let edge: String?
    @Environment(AppNavigation.self) private var navigation: AppNavigation?
    @Environment(\.screenSheet) private var isSheet

    func body(content: Content) -> some View {
        let wide = isColumn(navigation, inSheet: isSheet)
        if wide {
            content
                .listRowBackground(background(selected ? Color.selectedRow : Color.surface1))
                .foregroundStyle(selected ? AnyShapeStyle(Color.text) : AnyShapeStyle(.foreground))
                .environment(\.rowFaintInk, selected ? .rowFaint : .faint)
        } else if ring {
            content.listRowBackground(background(selected ? Color.selectedRow : Color.surface1))
        } else if always {
            content.listRowBackground(selected ? Color.selectedRow : nil)
        } else {
            // With no colour at the edge the row keeps the ground of the system.
            content.listRowBackground(edge == nil ? nil : background(Color.surface1))
        }
    }

    private func background(_ fill: Color) -> some View {
        fill.overlay {
            if let edge = Color.toneFill(edge) { RowEdge(edge) }
            if ring {
                RoundedRectangle(cornerRadius: 26, style: .continuous).strokeBorder(Color.accentColor, lineWidth: 1.5)
            }
        }
    }
}

extension View {
    func columnList() -> some View {
        modifier(ColumnList())
    }

    func formList() -> some View {
        listStyle(.insetGrouped)
    }

    func columnRow(selected: Bool = false, always: Bool = false, ring: Bool = false, edge: String? = nil) -> some View {
        modifier(ColumnRow(selected: selected, always: always, ring: ring, edge: edge))
    }

    func bareRow() -> some View {
        listRowBackground(Color.clear)
    }

    func bareEditor() -> some View {
        scrollContentBackground(.hidden)
    }
}
