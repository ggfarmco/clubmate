import SwiftUI

import CompanionKit

extension EnvironmentValues {
    @Entry var choiceTiles = false
}

struct ChoiceNode: View {
    let node: SDUINode
    let context: SDUIContext

    @State private var own = SDUIFormState()
    @State private var focusOther = false
    @Environment(\.holdsField) private var holdsField
    @FocusState private var otherFocused: Bool
    @Environment(\.sduiForm) private var shared
    @Environment(\.sduiInset) private var inset
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.sduiQuiet) private var quiet
    @Environment(\.choiceTiles) private var tiles
    @Environment(DecisionDesk.self) private var desk: DecisionDesk?

    private static let numberSize = 24.0
    private static let otherLines = 6

    private var form: SDUIFormState { shared ?? own }
    private var options: [SDUIChoiceOption] { node.choiceOptions() }
    private var other: SDUIChoiceOther? { node.choiceOther() }
    private var question: String? { node.string("text") }
    private var radio: Bool { node.string("style") == "radio" }
    private var number: Int? { node.props["number"]?.numberValue.flatMap { Int(exactly: $0) } }
    private var title: String? { node.string("title").flatMap { $0.isEmpty ? nil : $0 } }
    private var otherText: String? { other.flatMap { form.values[$0.id]?.stringValue } }

    private var typingFold: String? {
        guard !PadLayout.on(sizeClass), desk?.typingIn != nil, options.count > 1 else { return nil }
        return node.string("foldTyping")
    }

    private var shownOptions: [SDUIChoiceOption] {
        guard typingFold != nil else { return options }
        let picks = form.picks(node)
        return options.filter { picks.contains($0.value) }
    }

    private var answer: String? {
        let picks = form.picks(node)
        var labels = options.filter { picks.contains($0.value) }.map(\.label)
        if let otherText, !otherText.isEmpty { labels.append(otherText) }
        return labels.isEmpty ? nil : labels.joined(separator: ", ")
    }

    var body: some View {
        Group {
            if form.unfolded(node) { unfolded } else { folded }
        }
        .padding(.horizontal, inset)
        .frame(maxWidth: .infinity, alignment: .leading)
        .onChange(of: options, initial: true) { form.restore(node) }
        .onChange(of: other) {
            if !otherFocused { form.restore(node) }
        }
        .onChange(of: node, initial: true) {
            if shared == nil { own.update(SDUINode(type: "form", children: [node]), context: context) }
        }
        .onChange(of: desk?.asksFocus) { _, ask in
            guard let ask, ask.id == other?.id else { return }
            focusOther = ask.on
            otherFocused = ask.on
        }
        .onChange(of: otherFocused) { _, now in
            desk?.typing(other?.id, now)
            holdsField?(now ? other?.id : nil)
            if !now { form.flush() }
        }
    }

    private var folded: some View {
        Button { form.open(node) } label: {
            VStack(spacing: 0) {
                Divider()
                HStack(spacing: 10) {
                    if answer == nil {
                        mark
                    } else {
                        Image(systemName: "checkmark")
                            .foregroundStyle(Color.successInk)
                            .frame(width: Self.numberSize)
                    }
                    if let title {
                        Text(title)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(1)
                            .layoutPriority(1)
                    }
                    Text(answer ?? node.string("summary") ?? question ?? "")
                        .lineLimit(1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(minHeight: 48)
                Divider()
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityHint(node.string("change") ?? "")
        .padding(.top, -1)
    }

    private var unfolded: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let heading = title ?? question {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    mark
                    Text(heading).font(title == nil && number == nil ? .body : .headline)
                }
            }
            if let question, title != nil {
                Text(question)
                    .textSelection(.enabled)
            }
            if let quote = node.string("quote") {
                Text(quote)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            VStack(spacing: tiles ? 8 : 0) {
                ForEach(Array(shownOptions.enumerated()), id: \.element.id) { index, option in
                    if index > 0 { line }
                    if option.more {
                        link(option.label, key: option.shortcut) { form.pick(option.value, in: node) }
                            .disabled(node.bool("disabled") == true)
                    } else {
                        row(option.label, option.description, key: option.shortcut ?? option.hint, on: form.picks(node).contains(option.value)) { form.pick(option.value, in: node) }
                            .comboShortcut(tiles ? option.shortcut : nil)
                            .disabled(node.bool("disabled") == true)
                            .contextMenu {
                                if let action = node.string("asideAction") {
                                    Button("Ask aside", systemImage: "bubble.left") {
                                        context.run { await $0.fire(node, .named(action, .string(option.value))) }
                                    }
                                }
                                Button("Copy", systemImage: "doc.on.doc") {
                                    UIPasteboard.general.string = [option.label, option.description ?? ""].filter { !$0.isEmpty }.joined(separator: "\n")
                                }
                            }
                    }
                }
                if let typingFold {
                    if !shownOptions.isEmpty { line }
                    link(typingFold, key: nil) { desk?.typingIn.map { desk?.focus($0, false) } }
                }
                if let other {
                    if !options.isEmpty { line }
                    row(other.label, nil, key: other.shortcut ?? other.hint, on: otherText != nil) {
                        form.toggleOther(in: node)
                        focusOther = otherText != nil
                        otherFocused = focusOther
                    }
                    .comboShortcut(tiles ? other.shortcut : nil)
                    if otherText != nil { field(other) }
                }
            }
            .background(tiles ? .clear : Color.surface1, in: .rect(cornerRadius: 22))
        }
        .padding(.vertical, node.string("change") == nil ? 0 : 16)
    }

    @ViewBuilder
    private var mark: some View {
        if let number {
            Text("\(number)")
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .frame(width: Self.numberSize, height: Self.numberSize)
                .overlay(Circle().strokeBorder(Color.border, lineWidth: 1))
        }
    }

    @ViewBuilder
    private var line: some View {
        if !tiles { Divider().padding(.horizontal, 16) }
    }

    private func key(_ combo: String?) -> String? {
        guard !quiet, PadLayout.on(sizeClass), HardwareKeys.shared.connected, let combo else { return nil }
        return KeyCombo(combo)?.label ?? combo
    }

    private func link(_ label: String, key: String?, press: @escaping () -> Void) -> some View {
        Button(action: press) {
            HStack(spacing: 12) {
                Text(label)
                    .foregroundStyle(Color.accent)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if let key = self.key(key) {
                    Text(key)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            .padding(.horizontal, 16)
            .frame(minHeight: 48)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    private func row(_ label: String, _ description: String?, key: String?, on: Bool, press: @escaping () -> Void) -> some View {
        Button(action: press) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                Image(systemName: radio ? on ? "largecircle.fill.circle" : "circle" : on ? "checkmark.square.fill" : "square")
                    .font(.title3)
                    .foregroundStyle(on ? Color.accent : Color.captionInk)
                VStack(alignment: .leading, spacing: 2) {
                    Text(label).fontWeight(tiles ? .semibold : nil)
                    if let description, !description.isEmpty {
                        Text(description)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    }
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                if let key = self.key(key) {
                    Text(key)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .frame(minHeight: 48)
            .background {
                if tiles { RoundedRectangle(cornerRadius: 12).fill(on ? Color.accentWash : Color.ground) }
            }
            .overlay {
                if tiles { RoundedRectangle(cornerRadius: 12).strokeBorder(on ? Color.accentLine : Color.border, lineWidth: 1) }
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func field(_ other: SDUIChoiceOther) -> some View {
        TextField(other.placeholder ?? "", text: Binding(get: { otherText ?? "" }, set: { type($0, in: other) }), axis: .vertical)
            .lineLimit(1...Self.otherLines)
            .focused($otherFocused)
            .id(other.id)
            .onAppear {
                guard focusOther else { return }
                focusOther = false
                otherFocused = true
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(minHeight: 44)
            .background(Color.surface2, in: .rect(cornerRadius: 12))
            .overlay {
                if otherFocused { RoundedRectangle(cornerRadius: 12).strokeBorder(Color.accent, lineWidth: 1) }
            }
            .padding(.leading, tiles ? 0 : 48)
            .padding([.trailing, .bottom], tiles ? 0 : 16)
            .accessibilityIdentifier("choice.other")
    }

    private func type(_ text: String, in other: SDUIChoiceOther) {
        guard otherText != nil else { return }
        form.values[other.id] = .string(text)
        context.draft?(other.id, .string(text))
        form.typed(other.id)
        form.typed(node.id)
    }
}
