import Foundation

import ClubmateProtocol

public struct PlaceStep: Codable, Sendable, Equatable {
    public var ref: ScreenRef

    public init(ref: ScreenRef) {
        self.ref = ref
    }
}

public struct WindowPlace: Codable, Sendable, Equatable {
    private static let wiki = "wiki"
    private static let page = "page"

    public var workspace: WorkspaceRef
    public var section: String?
    public var stacks: [String: [PlaceStep]] = [:]
    public var roots: [String: String] = [:]
    /// The screen the user put in the column beside a page, by the address of the page.
    public internal(set) var besides: [String: ScreenRef]?
    /// What the shell of the client keeps for this window: which page is in front, widths, folds, recents.
    public internal(set) var shell: JSONValue?
    var chatWithoutPage: String?
    public internal(set) var chatDraft: String?

    public init(workspace: WorkspaceRef) {
        self.workspace = workspace
    }

    public var step: PlaceStep? {
        section.flatMap { stacks[$0]?.last }
    }

    public var chatPage: String? {
        guard let page = wikiPage, page != chatWithoutPage else { return nil }
        return page
    }

    var wikiPage: String? {
        stacks[Self.wiki]?.last?.ref.params[Self.page]
    }

    mutating func push(_ ref: ScreenRef, in section: String) {
        guard stacks[section]?.last?.ref != ref else { return }
        stacks[section, default: []].append(PlaceStep(ref: ref))
    }

    mutating func replace(_ ref: ScreenRef, in section: String) {
        guard let last = stacks[section]?.indices.last else { return push(ref, in: section) }
        guard stacks[section]?[last].ref != ref else { return }
        stacks[section]?[last] = PlaceStep(ref: ref)
    }

    mutating func pop(in section: String, to depth: Int? = nil) {
        let count = stacks[section]?.count ?? 0
        guard count > 1 else { return }
        stacks[section]?.removeLast(count - min(max(depth ?? count - 1, 1), count))
    }
}
