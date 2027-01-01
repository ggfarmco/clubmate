import SwiftUI

import CompanionKit

/// A text field that can name a person with `@`. The field of a form and the post at the foot of a page share it.
@MainActor
struct MentionTyping {
    let mentions: [SDUIMention]
    let text: String
    @Binding var pick: MentionPick
    @Binding var selection: TextSelection?
    /// Puts the text into the field only.
    let show: (String) -> Void
    /// Puts the text into the field and into the form.
    let write: (String) -> Void
    let focus: () -> Void

    func typed(_ value: String) {
        guard value != text else { return }
        if let picked = pick.picked, MentionPick.isReturn(value, from: text) { return returned(value, picked) }
        pick.typed(value, from: text, in: mentions)
        write(value)
    }

    /// Return: the field writes its own text once more after it, so the name goes in after that.
    func returned(_ value: String, _ picked: SDUIMention) {
        let (before, open) = (text, pick)
        show(value)
        focus()
        Task {
            show(before)
            put(picked, from: open, in: before)
        }
    }

    func take(_ row: SDUIMention) {
        put(row, from: pick, in: text)
    }

    private func put(_ row: SDUIMention, from open: MentionPick, in text: String) {
        guard let list = open.list else { return }
        let (range, name) = list.edit(row, in: text)
        let start = String.Index(utf16Offset: range.lowerBound, in: text), end = String.Index(utf16Offset: range.upperBound, in: text)
        let value = text.replacingCharacters(in: start..<end, with: name)
        var next = open
        next.close()
        next.typed(value, from: text, in: mentions)
        pick = next
        write(value)
        selection = TextSelection(insertionPoint: String.Index(utf16Offset: range.lowerBound + name.utf16.count, in: value))
        focus()
    }

    fileprivate func press(_ key: KeyPress) -> KeyPress.Result {
        guard pick.list != nil, key.modifiers.isDisjoint(with: [.command, .control, .option, .shift]) else { return .ignored }
        switch key.key {
        case .upArrow: pick.step(-1)
        case .downArrow: pick.step(1)
        default: pick.close()
        }
        return .handled
    }

    fileprivate func moved(_ selection: TextSelection?) {
        guard pick.list != nil, case .selection(let range)? = selection?.indices, range.upperBound <= text.endIndex else { return }
        pick.moved(to: range.upperBound.utf16Offset(in: text))
    }
}

extension View {
    /// The arrows, Escape and the caret of the field move and close the list of names.
    func mentionKeys(_ typing: MentionTyping) -> some View {
        onKeyPress(keys: [.upArrow, .downArrow, .escape], phases: [.down, .repeat], action: typing.press)
            .onChange(of: typing.selection) { _, now in typing.moved(now) }
    }
}
