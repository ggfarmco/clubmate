import SwiftUI

import ClubmateKit

struct FilePickerView: View {
    let model: FilePickerModel
    let dismiss: () -> Void

    @Environment(\.theme) private var theme

    private static let visibleRows = 14

    var body: some View {
        VStack(spacing: 0) {
            PaletteField(
                text: Binding(get: { model.query }, set: { model.update($0) }),
                placeholder: "Attach file",
                move: model.move,
                submit: choose,
                cancel: dismiss
            )
            .frame(height: 30)
            .padding(.horizontal, theme.gutter)
            theme.border.frame(height: 1)
            results
                .padding(.vertical, theme.spacing.s)
            if let footer {
                theme.border.frame(height: 1)
                PickerLine(text: footer, font: theme.uiSmall, height: theme.rowHeight)
            }
        }
        .frame(width: 560)
        .modifier(PickerChrome())
        .onAppear { model.update("") }
        .onDisappear { model.cancel() }
    }

    @ViewBuilder private var results: some View {
        if let message {
            PickerLine(text: message, font: theme.ui, height: theme.rowHeight + 2)
        } else {
            PickerRows(items: model.results, selection: model.selection, height: (theme.rowHeight + 2) * CGFloat(min(model.results.count, Self.visibleRows))) { index, match in
                row(match, selected: index == model.selection)
                    .id(match.id)
                    .onTapGesture {
                        model.select(index)
                        choose()
                    }
            }
        }
    }

    private var footer: String? {
        guard model.status == .ready else { return nil }
        if model.capped { return "Index capped at 200 000 files" }
        return model.truncated ? "More results — keep typing" : nil
    }

    private var message: String? {
        switch model.status {
        case .indexing: "Indexing…"
        case .failed(let error): error
        case .ready: model.results.isEmpty ? (model.query.isEmpty ? "No files" : "No matches") : nil
        }
    }

    private func row(_ match: FilePickerMatch, selected: Bool) -> some View {
        let start = match.nameStart
        let end = match.path.unicodeScalars.count
        return HStack(spacing: theme.gutter) {
            Text(highlighted(match.runs(in: start..<end), base: theme.foreground))
                .font(theme.strong)
            Text(highlighted(match.runs(in: 0..<max(start - 1, 0)), base: theme.muted))
                .truncationMode(.path)
            Spacer(minLength: theme.gutter)
        }
        .pickerRow(selected: selected)
    }

    private func highlighted(_ runs: [HighlightRun], base: Color) -> AttributedString {
        runs.reduce(into: AttributedString()) { text, run in
            var part = AttributedString(run.text)
            part.foregroundColor = run.matched ? theme.accentInk : base
            text += part
        }
    }

    private func choose() {
        Task { await model.choose() }
    }
}

extension View {
    func filePicker(_ session: WorkspaceSession?) -> some View {
        overlay(alignment: .top) {
            if let session, session.overlay == .pickFile, let model = session.filePicker {
                FilePickerView(model: model) { [weak session] in session?.close(.pickFile) }
                    .onClickOutside { [weak session] in session?.close(.pickFile) }
                    .id(ObjectIdentifier(model))
                    .padding(.top, Theme.fallback.spacing.overlay)
            }
        }
    }
}
