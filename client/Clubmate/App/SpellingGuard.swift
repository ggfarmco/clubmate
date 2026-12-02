import AppKit

import ClubmateKit

@MainActor
final class SpellingGuard: NSObject {
    private final class Applied {
        let version: Int
        let words: Set<String>

        init(version: Int, words: Set<String>) {
            self.version = version
            self.words = words
        }
    }

    private let settings: AppSettings
    private let views = NSMapTable<NSTextView, Applied>.weakToStrongObjects()
    private var user: [String] = []
    private var kept: [String] = []
    private var keptSet: Set<String> = []
    private var version = 0

    init(settings: AppSettings) {
        self.settings = settings
        super.init()
        refresh()
        NotificationCenter.default.addObserver(self, selector: #selector(selectionChanged(_:)), name: NSTextView.didChangeSelectionNotification, object: nil)
    }

    @objc private func selectionChanged(_ note: Notification) {
        guard let view = note.object as? NSTextView else { return }
        keep(in: view)
    }

    private func refresh() {
        guard settings.spellingWords != user || version == 0 else { return }
        user = settings.spellingWords
        kept = SpellingWords.kept(user: user)
        keptSet = Set(kept)
        version += 1
    }

    private func keep(in view: NSTextView) {
        guard view.isEditable else { return }
        let tag = view.spellCheckerDocumentTag
        let checker = NSSpellChecker.shared
        let applied = views.object(forKey: view)
        let learned = SpellingWords.learned(ignored: checker.ignoredWords(inSpellDocumentWithTag: tag) ?? [], applied: applied?.words ?? keptSet)
        if !learned.isEmpty { settings.learnSpelling(learned) }
        refresh()
        guard applied?.version != version else { return }
        checker.setIgnoredWords(kept, inSpellDocumentWithTag: tag)
        views.setObject(Applied(version: version, words: keptSet), forKey: view)
        guard view.isContinuousSpellCheckingEnabled, !view.string.isEmpty else { return }
        view.isContinuousSpellCheckingEnabled = false
        view.isContinuousSpellCheckingEnabled = true
    }
}
