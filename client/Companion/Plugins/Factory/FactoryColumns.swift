import CompanionKit

/// The touch tree keeps these sections in reading order. Move complete
/// sections, including their buttons, without changing any action target.
struct FactoryColumns {
    let main: SDUINode
    let side: SDUINode

    init?(_ scroll: SDUINode) {
        guard scroll.children.count == 1, var body = scroll.children.first, body.type == "stack",
              let pages = body.children.first(where: { $0.id?.hasSuffix("/pages") == true }),
              let id = pages.id else { return nil }
        let prefix = String(id.dropLast("pages".count))
        let paths = ["pages", "files", "decided", "about"].map { prefix + $0 }
        func belongs(_ node: SDUINode) -> Bool {
            if let id = node.id, paths.contains(where: { id == $0 || id.hasPrefix($0 + "/") }) { return true }
            return node.children.contains(where: belongs)
        }
        var aside = body
        aside.children = body.children.filter(belongs)
        body.children.removeAll(where: belongs)
        var column = scroll
        column.children = [body]
        main = column
        side = aside
    }
}
