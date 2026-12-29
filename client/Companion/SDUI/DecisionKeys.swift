import SwiftUI
import UIKit

import CompanionKit

struct DecisionKey: Equatable {
    let text: String
    let modifiers: EventModifiers
    let repeats: Bool

    var bare: Bool { modifiers.isDisjoint(with: [.command, .control, .option]) }

    func fires(_ combo: String?) -> Bool {
        guard let combo = combo.flatMap(KeyCombo.init) else { return false }
        let wanted: [(Bool, EventModifiers)] = [(combo.command, .command), (combo.control, .control), (combo.option, .option), (combo.shift, .shift)]
        return wanted.allSatisfy { $0.0 == modifiers.contains($0.1) } && combo.charactersIgnoringModifiers.lowercased() == text
    }
}

extension DecisionKey {
    private static let named: [UIKeyboardHIDUsage: String] = [
        .keyboardReturnOrEnter: "return", .keypadEnter: "return", .keyboardEscape: "esc", .keyboardDeleteOrBackspace: "delete", .keyboardSpacebar: "space",
        .keyboardUpArrow: "up", .keyboardDownArrow: "down", .keyboardLeftArrow: "left", .keyboardRightArrow: "right", .keyboard0: "0", .keyboardSlash: "/",
    ]

    init?(_ key: UIKey) {
        let code = key.keyCode.rawValue
        let letter = code - UIKeyboardHIDUsage.keyboardA.rawValue
        let digit = code - UIKeyboardHIDUsage.keyboard1.rawValue
        let name = (0..<26).contains(letter) ? String(UnicodeScalar(UInt8(97 + letter))) : (0..<9).contains(digit) ? String(digit + 1) : Self.named[key.keyCode]
        guard let name, let combo = KeyCombo(name) else { return nil }
        let flags: [(UIKeyModifierFlags, EventModifiers)] = [(.command, .command), (.control, .control), (.alternate, .option), (.shift, .shift)]
        text = combo.charactersIgnoringModifiers.lowercased()
        modifiers = flags.reduce(into: EventModifiers()) { if key.modifierFlags.contains($1.0) { $0.insert($1.1) } }
        repeats = false
    }

    init(_ press: KeyPress) {
        text = press.key == .delete ? "\u{7f}" : String(press.key.character).lowercased()
        modifiers = press.modifiers
        repeats = press.phase == .repeat
    }
}

struct DecisionKeys: ViewModifier {
    let on: Bool
    let listens: Bool
    let settled: Bool
    let commands: [String]
    let press: (DecisionKey) -> Bool

    func body(content: Content) -> some View {
        if on {
            content
                .background { KeyCatcher(listens: listens, settled: settled, commands: commands, press: press).accessibilityHidden(true) }
                .onKeyPress(phases: [.down, .repeat]) { item in
                    let key = DecisionKey(item)
                    guard !commands.contains(where: key.fires) else { return .ignored }
                    return press(key) ? .handled : .ignored
                }
        } else {
            content
        }
    }
}

struct KeyCatcher: UIViewRepresentable {
    let listens: Bool
    let settled: Bool
    let commands: [String]
    let press: (DecisionKey) -> Bool

    func makeUIView(context: Context) -> KeyCatcherView {
        KeyCatcherView()
    }

    func updateUIView(_ view: KeyCatcherView, context: Context) {
        view.press = press
        view.listen(listens, settled: settled)
        view.command(commands)
    }

    static func dismantleUIView(_ view: KeyCatcherView, coordinator: ()) {
        view.command([])
    }
}

final class KeyCatcherView: UIView {
    var press: ((DecisionKey) -> Bool)?
    private var listens = false
    private var settled = false
    private var combos: [String] = []
    private var given: [UIKeyCommand] = []
    private weak var owner: UIViewController?
    private let noKeyboard = UIView()
    private var retaking: Task<Void, Never>?

    private static let pause = Duration.milliseconds(300)

    override var canBecomeFirstResponder: Bool { listens }
    override var inputView: UIView? { noKeyboard }

    func listen(_ on: Bool, settled: Bool) {
        guard listens != on || self.settled != settled else { return }
        listens = on
        self.settled = settled
        take()
    }

    func command(_ combos: [String]) {
        guard combos != self.combos else { return }
        self.combos = combos
        give()
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        take()
        give()
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        let rest = presses.filter { item in item.key.flatMap(DecisionKey.init).map { press?($0) == true } != true }
        if !rest.isEmpty { super.pressesBegan(rest, with: event) }
    }

    override func resignFirstResponder() -> Bool {
        let gave = super.resignFirstResponder()
        if gave, listens { retake() }
        return gave
    }

    private func retake() {
        retaking?.cancel()
        retaking = Task { [weak self] in
            while true {
                try? await Task.sleep(for: Self.pause)
                guard !Task.isCancelled, let self, listens, let window, !isFirstResponder else { return }
                if !(UIResponder.first is UITextInput), window.rootViewController?.presentedViewController == nil {
                    becomeFirstResponder()
                    return
                }
            }
        }
    }

    private func take() {
        DispatchQueue.main.async { [weak self] in
            guard let self, window != nil else { return }
            if !listens {
                resignFirstResponder()
            } else if !(UIResponder.first is UITextInput) {
                becomeFirstResponder()
            } else {
                retake()
            }
        }
    }

    private func give() {
        given.forEach { owner?.removeKeyCommand($0) }
        given = []
        owner = window == nil ? nil : sequence(first: self as UIResponder, next: \.next).lazy.compactMap { $0 as? UIViewController }.first
        guard let owner, !combos.isEmpty else { return }
        given = combos.compactMap(UIKeyCommand.decision)
        given.forEach(owner.addKeyCommand)
        DecisionCommand.press = { [weak self] in self?.press?($0) }
    }
}

@MainActor
private enum DecisionCommand {
    static var press: (DecisionKey) -> Void = { _ in }
}

private extension UIKeyCommand {
    static func decision(_ combo: String) -> UIKeyCommand? {
        guard let combo = KeyCombo(combo) else { return nil }
        let input = combo.charactersIgnoringModifiers == "\u{1b}" ? inputEscape : combo.charactersIgnoringModifiers
        let flags: [(Bool, UIKeyModifierFlags)] = [(combo.command, .command), (combo.control, .control), (combo.option, .alternate), (combo.shift, .shift)]
        let command = UIKeyCommand(input: input, modifierFlags: flags.reduce(into: []) { if $1.0 { $0.insert($1.1) } }, action: #selector(UIViewController.decide))
        command.wantsPriorityOverSystemBehavior = true
        command.repeatBehavior = .nonRepeatable
        return command
    }
}

private extension UIViewController {
    @objc func decide(_ command: UIKeyCommand) {
        guard let input = command.input else { return }
        let flags: [(UIKeyModifierFlags, EventModifiers)] = [(.command, .command), (.control, .control), (.alternate, .option), (.shift, .shift)]
        DecisionCommand.press(DecisionKey(text: input == UIKeyCommand.inputEscape ? "\u{1b}" : input, modifiers: flags.reduce(into: []) { if command.modifierFlags.contains($1.0) { $0.insert($1.1) } }, repeats: false))
    }
}

private extension UIResponder {
    private static weak var found: UIResponder?

    static var first: UIResponder? {
        found = nil
        UIApplication.shared.sendAction(#selector(report), to: nil, from: nil, for: nil)
        return found
    }

    @objc func report() {
        Self.found = self
    }
}
