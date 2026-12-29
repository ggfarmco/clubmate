import Foundation
import Observation

@MainActor
@Observable
public final class WorkspaceUI {
    public let workspace: String
    public private(set) var sections: [SectionInfo] = []
    public private(set) var sectionsLoaded = false
    public private(set) var failure: String?
    @ObservationIgnored private weak var connection: ComputerConnection?

    public init(connection: ComputerConnection, workspace: String) {
        self.connection = connection
        self.workspace = workspace
        let live = connection.sections(in: workspace)
        sectionsLoaded = live != nil
        sections = live ?? connection.cache.load(sectionsKey, as: [SectionInfo].self) ?? []
    }

    private var sectionsKey: ListCache.Key {
        ListCache.Key(computer: connection?.computer.id ?? "", workspace: workspace, collection: "sections")
    }

    func received(_ sections: [SectionInfo]) {
        self.sections = sections
        sectionsLoaded = true
        connection?.cache.store(sections, sectionsKey)
    }
}
