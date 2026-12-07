import AppKit
import SwiftUI

import ClubmateKit
import ClubmateProtocol

struct EmptyPartList: View {
    let store: WorkspaceUIStore
    let part: PartID
    let slot: String
    let keyed: Bool

    @State private var model = EmptyPartModel()
    @State private var claim = 0
    @State private var focused = false
    @Environment(AppModel.self) private var app
    @Environment(\.focusRouter) private var router
    @Environment(\.theme) private var theme

    private var padEmpty: Bool {
        store.container.padShown && store.container.pad.activities.isEmpty && store.container.pad.parts.count == 1
    }

    private var reload: [String] {
        store.held + store.container.recent + ["\(store.activities.count)", store.container.active.keysPart?.activity ?? "", "\(store.container.padShown)"]
    }

    var body: some View {
        VStack(spacing: 0) {
            if padEmpty {
                title("Scratch pad · empty")
                    .padding(.horizontal, theme.spacing.m)
                    .padding(.top, theme.spacing.m)
            }
            HStack(spacing: theme.spacing.m) {
                Image(systemName: "magnifyingglass")
                    .font(.system(size: 11))
                    .foregroundStyle(theme.muted)
                PaletteField(
                    text: Binding(get: { model.query }, set: { model.type($0) }),
                    placeholder: "Type to filter",
                    move: { model.move($0) },
                    submit: choose,
                    cancel: { model.escape() },
                    autofocus: false,
                    fontSize: 12,
                    claim: claim,
                    onFocus: { focused = $0 }
                )
                .frame(height: 26)
                .testNode("part.empty/filter", role: "textField", label: model.query)
            }
            .padding(.horizontal, theme.spacing.m)
            .background(theme.background, in: RoundedRectangle(cornerRadius: theme.radius.m))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(focused ? theme.accent : theme.border, lineWidth: focused ? 1.5 : 1))
            .padding(theme.spacing.l)
            ScrollView {
                LazyVStack(spacing: 0) {
                    let rows = model.rows
                    if !model.query.isEmpty {
                        title(rows.isEmpty ? "No matches" : "Matches", count: rows.isEmpty ? nil : rows.count)
                    }
                    ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                        if let header = model.header(at: index) { title(header) }
                        item(row, selected: index == model.cursor)
                            .onTapGesture {
                                model.select(index)
                                choose()
                            }
                    }
                    if model.showsAll { all(selected: model.cursor == rows.count) }
                    Text(EmptyPartModel.dragHint)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.faint)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, theme.spacing.l)
                        .padding(.top, theme.spacing.l)
                }
                .padding(.horizontal, theme.spacing.m)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(PaneMarker(slot: slot))
        .reportsFocus(.keys("↑↓ · ↩ show · ⎋ clear"), focused, slot: slot)
        .onChange(of: router?.pending, initial: true) {
            if router?.take(slot) == true { claim += 1 }
        }
        .onChange(of: keyed, initial: true) {
            if keyed, !focused { claim += 1 }
        }
        .task(id: reload) { await refresh() }
        .testNode("part.empty", role: "list", label: slot)
    }

    private func title(_ text: String, count: Int? = nil) -> some View {
        HStack {
            Text(text)
            Spacer(minLength: theme.spacing.m)
            if let count { Text("\(count)") }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .padding(.horizontal, theme.spacing.m)
        .frame(height: 22)
    }

    private func item(_ row: EmptyPartRow, selected: Bool) -> some View {
        let activity = store.activities[row.id]
        let waiting = row.state == .notStarted
        return HStack(spacing: theme.spacing.m) {
            GlyphTile(mark: TileMark.of(row.id, in: store), state: row.state)
            Text(ActivityID.kind(of: row.id) == .nvim ? "nvim" : row.title)
                .font(theme.ui)
                .foregroundStyle(waiting && !selected ? theme.faint : theme.foreground)
                .lineLimit(1)
                .layoutPriority(1)
            if !row.worktree.isEmpty {
                Text("· \(row.worktree)")
                    .font(theme.ui)
                    .foregroundStyle(waiting && !selected ? theme.faint : theme.muted)
                    .lineLimit(1)
            }
            Spacer(minLength: theme.spacing.m)
            Text(waiting ? "not started" : row.word.isEmpty ? (activity?.kind.rawValue ?? "") : row.word)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
            if selected { enter(row.starts ? "Start" : "Show") }
        }
        .modifier(EmptyRow(selected: selected))
        .testNode("part.empty/row#\(row.id)", role: "row", label: row.title)
    }

    private func enter(_ verb: String) -> some View {
        HStack(spacing: theme.spacing.s) {
            KeyCapLabel(label: "↩")
            Text(verb)
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
        }
    }

    private func all(selected: Bool) -> some View {
        HStack(spacing: theme.spacing.m) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 11))
                .foregroundStyle(theme.muted)
                .frame(width: GlyphTile.size)
            Text(EmptyPartModel.allTitle)
                .font(theme.ui)
                .foregroundStyle(theme.text2)
            Spacer(minLength: 0)
            if selected { enter("Open") }
            KeyCapLabel(label: "⌘K")
        }
        .modifier(EmptyRow(selected: selected))
        .onTapGesture {
            model.select(model.rows.count)
            choose()
        }
        .testNode("part.empty/all", role: "row", label: EmptyPartModel.allTitle)
    }

    private func refresh() async {
        let suggestion = await store.suggestion()
        guard !Task.isCancelled else { return }
        model.update(suggestion: suggestion, known: store.activities, held: store.held, worktrees: store.worktreeNames())
    }

    private func choose() {
        switch model.choice {
        case .show(let id), .start(let id):
            store.show(id, in: part)
        case .all:
            guard let session = app.sessions.existing(store.workspaceID) else { return }
            session.openPicker(ActivityPicker.placeholder, source: FuzzyPickerModel.local { [store] in store.pickerItems() }) { [store, part] item in
                store.show(item.id, in: part)
            }
        case nil:
            break
        }
    }
}

private struct EmptyRow: ViewModifier {
    let selected: Bool

    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content
            .padding(.horizontal, theme.spacing.m)
            .frame(height: 24)
            .background(selected ? theme.selected : .clear, ignoresSafeAreaEdges: [])
            .overlay(alignment: .leading) {
                if selected { theme.accent.frame(width: 2) }
            }
            .contentShape(Rectangle())
    }
}
