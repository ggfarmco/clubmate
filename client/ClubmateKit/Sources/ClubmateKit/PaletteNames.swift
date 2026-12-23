import Foundation

import ClubmateProtocol

extension PaletteKind {
    public init?(activity: String) {
        let local = ActivityID.local(of: activity)
        switch ActivityID.plugin(of: activity) {
        case "agents" where local.hasPrefix("session/"): self = .session
        case "backlog" where local.hasPrefix("task/"): self = .task
        case "factory" where local.hasPrefix(CardVisit.page): self = .card
        case "wiki" where local.hasPrefix("page/"): self = .wiki
        case "docs" where local.hasPrefix(PaletteThing.fileLocal): self = .doc
        default: return nil
        }
    }
}

extension PaletteThing: Decodable {
    static let fileLocal = "file/"

    private enum CodingKeys: String, CodingKey {
        case activity, open, number, title, state, at, ended, parked, service, path
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let activity = try container.decode(String.self, forKey: .activity)
        guard let kind = PaletteKind(activity: activity) else {
            throw DecodingError.dataCorruptedError(forKey: .activity, in: container, debugDescription: "no kind: \(activity)")
        }
        self.init(
            id: activity, kind: kind,
            open: try container.decodeIfPresent(String.self, forKey: .open),
            number: try container.decodeIfPresent(Int.self, forKey: .number),
            title: try container.decode(String.self, forKey: .title),
            state: try container.decodeIfPresent(String.self, forKey: .state) ?? "",
            at: try container.decodeIfPresent(Int64.self, forKey: .at) ?? 0,
            ended: try container.decodeIfPresent(Bool.self, forKey: .ended) ?? false,
            parked: try container.decodeIfPresent(Bool.self, forKey: .parked) ?? false,
            service: try container.decodeIfPresent(Bool.self, forKey: .service) ?? false,
            path: try container.decodeIfPresent(String.self, forKey: .path)
        )
    }

    public static func doc(at path: String) -> String { "docs:" + fileLocal + path }

    static func file(_ activity: String) -> String? {
        let prefix = "docs:" + fileLocal
        return activity.hasPrefix(prefix) ? String(activity.dropFirst(prefix.count)) : nil
    }
}

struct PaletteItems: Decodable, Sendable {
    let items: [PaletteThing]
}

@MainActor
public final class PaletteNames {
    public typealias Load = @Sendable (PaletteKind) async throws -> [PaletteThing]

    public static let patience = Duration.milliseconds(100)

    private struct Group {
        var things: [PaletteThing] = []
        var answered: Date?
        var failed = false
        var call: Task<Void, Never>?
        var started: ContinuousClock.Instant?
    }

    var renamed: (([PaletteThing]) -> Void)?
    var changed: (() -> Void)?
    private var groups: [PaletteKind: Group] = [:]
    private let load: Load
    private let now: () -> Date

    public init(now: @escaping () -> Date = Date.init, load: @escaping Load) {
        self.now = now
        self.load = load
    }

    public func refresh(_ kinds: Set<PaletteKind>) {
        for kind in kinds where groups[kind]?.call == nil {
            let asked = now()
            var group = groups[kind] ?? Group()
            group.started = .now
            group.call = Task { [weak self, load] in
                let reply = try? await load(kind)
                self?.settle(kind, reply, asked)
            }
            groups[kind] = group
        }
    }

    private func settle(_ kind: PaletteKind, _ reply: [PaletteThing]?, _ asked: Date) {
        var group = groups[kind] ?? Group()
        group.call = nil
        group.things = reply ?? []
        group.answered = reply == nil ? nil : asked
        group.failed = reply == nil
        groups[kind] = group
        renamed?(group.things)
        changed?()
    }

    func awaited(_ kinds: Set<PaletteKind>) -> Set<PaletteKind> {
        kinds.filter { kind in groups[kind].map { $0.call != nil && $0.answered == nil && !$0.failed } ?? false }
    }

    func deadline(_ kinds: Set<PaletteKind>) -> ContinuousClock.Instant? {
        awaited(kinds).compactMap { groups[$0]?.started }.min().map { $0 + Self.patience }
    }

    func things(_ kinds: Set<PaletteKind>) -> [PaletteThing] {
        let pages = kinds.contains(.wiki) ? Set((groups[.wiki]?.things ?? []).compactMap(\.path)) : []
        return PaletteKind.allCases.filter(kinds.contains).flatMap { kind in
            let things = groups[kind]?.things ?? []
            return kind == .doc && !pages.isEmpty ? things.filter { $0.path.map(pages.contains) != true } : things
        }
    }

    func page(at path: String) -> String? {
        groups[.wiki]?.things.first { $0.path == path }?.id
    }

    func answered(_ kind: PaletteKind) -> Date? { groups[kind]?.answered }
}
