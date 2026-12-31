import Foundation
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class CardFolds {
    public static let shared = CardFolds(defaults: .standard)
    private static let key = "cardFolds"
    private static let limit = 200

    private var folded: [String]
    @ObservationIgnored private let defaults: UserDefaults

    public init(defaults: UserDefaults) {
        self.defaults = defaults
        folded = defaults.stringArray(forKey: Self.key) ?? []
    }

    public func contains(_ card: String) -> Bool { folded.contains(card) }

    public func toggle(_ card: String) {
        folded = Array((contains(card) ? folded.filter { $0 != card } : folded + [card]).suffix(Self.limit))
        defaults.set(folded, forKey: Self.key)
    }
}

@MainActor
@Observable
public final class FormState {
    public static let typingDelay = Duration.milliseconds(600)

    public var values: [String: JSONValue] = [:]
    public var openChoice: String?
    public var needsAny: [String] = []
    public var needsOther = false
    public var hold = UIFormHold()
    public var questions: [String] = []
    public var counter: FormCounter?
    public var others: [String: String] = [:]
    public var multis: Set<String> = []
    public var folds = false
    public var actionless = false
    public var unfolded = false
    /// The rows that the person opened in this form.
    public var openRows: Set<String> = []
    public private(set) var focusedField: String?
    @ObservationIgnored public internal(set) var key: String?
    public private(set) var submissions = 0
    public private(set) var save = UIFormSave()
    @ObservationIgnored public var autosave = false
    @ObservationIgnored public var keeps = false
    @ObservationIgnored public var seeds: [String: ChoiceSeed] = [:]
    @ObservationIgnored public var parked: [String: String] = [:]
    @ObservationIgnored private var pending: Task<Void, Never>?
    @ObservationIgnored private var touched: Set<String> = []
    @ObservationIgnored private var sending: Set<String> = []
    @ObservationIgnored private var mounts: [UUID] = []

    public init() {}

    public func mount(_ view: UUID) {
        mounts.removeAll { $0 == view }
        mounts.append(view)
    }

    public func unmount(_ view: UUID) {
        mounts.removeAll { $0 == view }
    }

    public var mounted: Bool { !mounts.isEmpty }

    public func sends(_ view: UUID) -> Bool {
        mounts.last.map { $0 == view } ?? true
    }

    public var dirty: Bool { save.dirty }
    public var saving: Bool { save.saving && autosave }
    public var unsent: Bool { !touched.isEmpty }

    public var unanswered: Bool {
        hold.holds(values) || blankOther || !needsAny.isEmpty && !needsAny.contains { UIForm.holds(values[$0]) }
    }

    private var blankOther: Bool {
        needsOther && others.values.contains { id in values[id].map { !UIForm.holds($0) } ?? false }
    }

    public var sendLabel: String? { counter?.sendLabel(values, others: others) }
    public var pickedLabel: String? { counter?.pickedLabel(values) }

    public func question(after id: String) -> String? {
        guard let index = questions.firstIndex(of: id) else { return nil }
        return questions[(index + 1)...].first { !answered($0) }
    }

    public func answered(_ question: String) -> Bool {
        UIForm.holds(values[question]) || UIForm.holds(others[question].flatMap { values[$0] })
    }

    public var next: String? {
        guard let openChoice, multis.contains(openChoice) || others[openChoice].flatMap({ values[$0] }) != nil else { return nil }
        return question(after: openChoice) ?? questions.first { $0 != openChoice && !answered($0) }
    }

    public func focus(_ field: String, _ on: Bool) {
        if on { focusedField = field } else if focusedField == field { focusedField = nil }
    }

    public func posted() {
        guard folds else { return }
        values = [:]
        unfolded = false
    }

    public func touch(_ id: String) {
        touched.insert(id)
        sending.remove(id)
    }

    public func draft(_ id: String) -> JSONValue? {
        drafted(id) ? values[id] : nil
    }

    public func drafted(_ id: String) -> Bool {
        !autosave && touched.contains(id)
    }

    /// A closed row draws no fields, so what it had goes out of date: only what the person changed stays.
    public func forget(_ ids: Set<String>) {
        values = values.filter { !ids.contains($0.key) || typed($0.key) }
    }

    /// The person changed this field, and the core did not take it yet.
    public func typed(_ id: String) -> Bool {
        touched.contains(id) || sending.contains(id)
    }

    public func submit() {
        guard !unanswered else { return }
        pending?.cancel()
        pending = nil
        submissions += 1
    }

    public func edited(after delay: Duration? = nil) {
        guard autosave else { return }
        if !save.dirty { save.edited() }
        pending?.cancel()
        guard let delay else { return submit() }
        pending = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            self?.submit()
        }
    }

    public func flush() {
        if dirty { submit() }
    }

    public func sent() {
        pending?.cancel()
        pending = nil
        sending = touched
        if !keeps { touched.removeAll() }
        save.sent()
    }

    public func answered(_ ok: Bool = true) {
        if keeps {
            if ok { touched.subtract(sending) }
        } else if !ok {
            touched.formUnion(sending)
        }
        sending.removeAll()
        save.answered()
    }
}
