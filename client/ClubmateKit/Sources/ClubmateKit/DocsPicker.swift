import Foundation

extension DocEntry {
    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let path = fields["path"]?.stringValue else { return nil }
        self.init(path: path, rel: fields["rel"]?.stringValue ?? path, kind: fields["kind"]?.stringValue ?? "markdown", modified: nil, agent: fields["agent"]?.boolValue ?? false)
    }

    public var icon: String {
        if agent { return "sparkles" }
        return kind == "artifact" ? "chart.bar.doc.horizontal" : "doc.richtext"
    }
}

@MainActor
public final class DocsPicker {
    public nonisolated static let listCommand = "docs.list"
    public nonisolated static let openCommand = "docs.open"

    private let run: WorktreeModel.Run
    private var items: [PickerItem]?

    public init(run: @escaping WorktreeModel.Run) {
        self.run = run
    }

    public var source: FuzzyPickerModel.Source {
        { [self] query in
            if items == nil {
                switch await run(CommandInvocation(id: Self.listCommand, args: .object([:]))) {
                case .success(let value):
                    items = (value.objectValue?["docs"]?.arrayValue ?? []).compactMap(DocEntry.init).map {
                        PickerItem(id: $0.path, label: $0.rel, icon: $0.icon)
                    }
                case .failure(let error):
                    return .failure(error)
                }
            }
            return .success(FuzzyRank.rank(items ?? [], query: query, text: \.label))
        }
    }
}
