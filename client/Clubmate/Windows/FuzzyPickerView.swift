import SwiftUI

import ClubmateKit

struct FuzzyPickerList: View {
    let model: FuzzyPickerModel
    let choose: (PickerItem) -> Void
    /// ⌘↩ with the typed text.
    var alternate: ((String) -> Void)?
    let dismiss: () -> Void

    @State private var submitting = false
    @Environment(\.theme) private var theme

    private static let visibleRows = 12

    var body: some View {
        VStack(spacing: 0) {
            PaletteField(
                text: Binding(get: { model.query }, set: { model.update($0) }),
                placeholder: model.placeholder,
                move: model.move,
                submit: submit,
                cancel: dismiss,
                commandSubmit: alternate.map { alternate in { alternate(model.query) } }
            )
            .frame(height: 30)
            .testNode("picker.field", role: "textField")
            .padding(.horizontal, theme.gutter)
            theme.border.frame(height: 1)
            results
                .padding(.vertical, theme.spacing.s)
        }
        .onAppear { model.update("") }
        .onDisappear { model.cancel() }
        .testNode("picker", role: "list", label: model.placeholder)
    }

    @ViewBuilder private var results: some View {
        if let message {
            PickerLine(text: message, font: theme.ui, height: theme.rowHeight + 2)
        } else {
            PickerRows(items: model.items, selection: model.selection, height: (theme.rowHeight + 2) * CGFloat(min(model.items.count + model.headerCount, Self.visibleRows))) { index, item in
                if let header = model.header(at: index) {
                    PickerLine(text: header, font: theme.uiSmall, height: theme.rowHeight + 2)
                }
                row(item, selected: index == model.selection)
                    .id(item.id)
                    .onTapGesture {
                        model.select(index)
                        submit()
                    }
            }
        }
    }

    private var message: String? {
        if let failure = model.failure { return failure }
        guard model.items.isEmpty else { return nil }
        return model.loaded ? "No matches" : "Loading"
    }

    private func row(_ item: PickerItem, selected: Bool) -> some View {
        // The detail of a worktree or branch row is Clubmate's word: the name shortens, not the word.
        let worded = item.id.hasPrefix("tree:") || item.id.hasPrefix("branch:")
        return HStack(spacing: theme.gutter) {
            if item.icon.isEmpty {
                Image(systemName: "checkmark")
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(theme.accentInk)
                    .opacity(item.checked ? 1 : 0)
                    .frame(width: 10)
            } else {
                Image(systemName: item.icon)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .frame(width: 14)
            }
            Text(item.label)
                .foregroundStyle(item.faint ? theme.faint : theme.foreground)
                .truncationMode(item.icon.isEmpty ? .label : .path)
                .help(item.label)
                .layoutPriority(1)
            Spacer(minLength: theme.gutter)
            Text(item.detail)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .fixedSize(horizontal: worded, vertical: false)
                .layoutPriority(worded ? 2 : 0)
        }
        .pickerRow(selected: selected)
    }

    private func submit() {
        guard !submitting else { return }
        submitting = true
        Task {
            defer { submitting = false }
            guard let item = await model.choose() else { return }
            dismiss()
            choose(item)
        }
    }
}

extension View {
    func fuzzyPicker(_ session: WorkspaceSession?) -> some View {
        overlay(alignment: .top) {
            if let session, session.overlay == .picker, let request = session.picker {
                FuzzyPickerList(model: request.model, choose: request.choose) { session.close(.picker) }
                    .frame(width: 480)
                    .modifier(PickerChrome())
                    .onClickOutside { session.close(.picker) }
                    .id(ObjectIdentifier(request.model))
                    .padding(.top, Theme.fallback.spacing.overlay)
            }
        }
    }
}

struct PickerChrome: ViewModifier {
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content
            .background(theme.surface3)
            .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).stroke(theme.borderStrong, lineWidth: 1))
            .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
    }
}
