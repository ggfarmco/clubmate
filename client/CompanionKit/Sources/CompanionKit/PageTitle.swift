import ClubmateProtocol

extension SDUINode {
    /// The name of the page in its own text: the title of its header, or its first line of the style `title`. The page of a run has the name of its job there and "name / Run" in the bar. Nil for a page that does not say its name.
    public func titleInText(_ title: String) -> String? {
        let header = firstNode(type: "header")?.string("title") ?? ""
        if !header.isEmpty, title == header || title.hasPrefix(header + " / ") { return header }
        return title.isEmpty ? nil : titleLine(title)
    }

    /// The line says the title alone or among other words, as "812  node server.js" of the process node.
    private func titleLine(_ title: String) -> String? {
        if type == "text", string("style") == "title" { return string("text").flatMap { $0.contains(title) ? $0 : nil } }
        return children.lazy.compactMap { $0.titleLine(title) }.first
    }

    /// The field of the header that the page shows as its system search.
    public var pageSearch: SDUINode? {
        firstNode(type: "header")?.headerField.flatMap { $0.node.string("search") == nil ? nil : $0.node }
    }
}
