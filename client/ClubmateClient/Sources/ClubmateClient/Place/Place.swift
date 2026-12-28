import Foundation
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class Place {
    public let window: String
    public private(set) var current: WindowPlace?

    @ObservationIgnored private let storage: any ClientStorage
    @ObservationIgnored private var unsaved: [WorkspaceRef: WindowPlace] = [:]
    @ObservationIgnored private var asked: WorkspaceRef?
    @ObservationIgnored private var saving: Task<Void, Never>?

    public init(window: String, storage: any ClientStorage) {
        self.window = window
        self.storage = storage
    }

    public func restore() async throws {
        let last = try await storage.place(window, nil)
        if current == nil, asked == nil { current = last }
    }

    public func show(_ workspace: WorkspaceRef) async throws {
        asked = workspace
        guard current?.workspace != workspace else { return }
        await flush()
        let stored = try await storage.place(window, workspace)
        guard asked == workspace, current?.workspace != workspace else { return }
        edit(from: stored ?? WindowPlace(workspace: workspace)) { _ in }
    }

    public func select(_ section: String, home: ScreenRef? = nil) {
        edit {
            $0.section = section
            if let home, $0.stacks[section]?.isEmpty ?? true { $0.push(home, in: section) }
        }
    }

    public func push(_ ref: ScreenRef, in section: String) {
        edit { $0.push(ref, in: section) }
    }

    public func replace(_ ref: ScreenRef, in section: String) {
        edit { $0.replace(ref, in: section) }
    }

    public func pop(in section: String, to depth: Int? = nil) {
        edit { $0.pop(in: section, to: depth) }
    }

    public func follow(_ nav: ScreenNav, from ref: ScreenRef, in section: String) {
        func target(_ to: ScreenNav.Target) -> ScreenRef {
            ScreenRef(workspace: ref.workspace, route: to.route, params: to.params ?? [:])
        }
        edit {
            guard $0.stacks[section]?.last?.ref == ref else { return }
            if nav.pop == true { $0.pop(in: section) }
            if let to = nav.replace { $0.replace(target(to), in: section) }
            if let to = nav.push { $0.push(target(to), in: section) }
        }
    }

    public func setRoot(_ root: String?, of folder: String) {
        edit { $0.roots[folder] = root }
    }

    public func setBeside(_ ref: ScreenRef?, of page: String) {
        edit { place in
            var besides = place.besides ?? [:]
            besides[page] = ref
            place.besides = besides.isEmpty ? nil : besides
        }
    }

    public func keep(shell: JSONValue) {
        edit { $0.shell = shell }
    }

    public func removeChatPage() {
        edit { $0.chatWithoutPage = $0.wikiPage }
    }

    public func draftChat(_ text: String) {
        edit { $0.chatDraft = text.isEmpty ? nil : text }
    }

    public func chatSent() {
        edit { $0.chatWithoutPage = nil }
    }

    public func closeWindow() async throws {
        await flush()
        current = nil
        try await storage.dropPlaces(window: window)
    }

    public func flush() async {
        if saving == nil { save() }
        await saving?.value
    }

    private func edit(from start: WindowPlace? = nil, _ body: (inout WindowPlace) -> Void) {
        guard var next = start ?? current else { return }
        body(&next)
        guard next != current else { return }
        current = next
        unsaved[next.workspace] = next
        save()
    }

    private func save() {
        guard saving == nil, !unsaved.isEmpty else { return }
        saving = Task {
            while let (workspace, place) = unsaved.first {
                do {
                    try await storage.write(place, window: window)
                } catch {
                    break
                }
                if unsaved[workspace] == place { unsaved[workspace] = nil }
            }
            saving = nil
        }
    }
}
