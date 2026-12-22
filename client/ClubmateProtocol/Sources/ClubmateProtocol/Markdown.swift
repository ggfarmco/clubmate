import Foundation

public struct MarkdownListItem: Sendable, Hashable {
    public let marker: String
    public let depth: Int
    public let text: String

    public init(marker: String, depth: Int, text: String) {
        self.marker = marker
        self.depth = depth
        self.text = text
    }
}

public enum MarkdownAlign: Sendable, Hashable {
    case none
    case left
    case center
    case right
}

public enum MarkdownBlock: Sendable, Hashable {
    case heading(level: Int, text: String)
    case paragraph(String)
    case list([MarkdownListItem])
    case quote(String)
    case table(header: [String], align: [MarkdownAlign], rows: [[String]])
    case code(language: String, text: String)
    case mermaid(String)
}

public enum Markdown {
    public static func blocks(_ source: String) -> [MarkdownBlock] {
        var blocks: [MarkdownBlock] = []
        var paragraph: [String] = []
        var items: [MarkdownListItem] = []
        var quote: [String] = []
        var table: (header: [String], align: [MarkdownAlign], rows: [[String]])?
        var fence: (marker: String, language: String, lines: [String])?

        func flush() {
            if !paragraph.isEmpty { blocks.append(.paragraph(paragraph.joined(separator: "\n"))) }
            if !items.isEmpty { blocks.append(.list(items)) }
            if !quote.isEmpty { blocks.append(.quote(quote.joined(separator: "\n"))) }
            if let open = table { blocks.append(.table(header: open.header, align: open.align, rows: open.rows)) }
            paragraph = []
            items = []
            quote = []
            table = nil
        }

        let lines = source.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
        var index = 0
        while index < lines.count {
            let line = lines[index]
            index += 1
            if let open = fence {
                if closesFence(line, marker: open.marker) {
                    let text = open.lines.joined(separator: "\n")
                    blocks.append(open.language.lowercased() == "mermaid" ? .mermaid(text) : .code(language: open.language, text: text))
                    fence = nil
                } else {
                    fence?.lines.append(line)
                }
                continue
            }
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if !quote.isEmpty, !trimmed.hasPrefix(">") { flush() }
            if let open = table {
                if trimmed.contains("|") {
                    table?.rows.append(fit(cells(trimmed), open.header.count))
                    continue
                }
                flush()
            }
            if let marker = fenceMarker(trimmed) {
                flush()
                fence = (marker, String(trimmed.dropFirst(marker.count)).trimmingCharacters(in: .whitespaces), [])
            } else if trimmed.isEmpty {
                flush()
            } else if let heading = heading(trimmed) {
                flush()
                blocks.append(heading)
            } else if trimmed.hasPrefix(">") {
                if quote.isEmpty { flush() }
                quote.append(trimmed.dropFirst().trimmingCharacters(in: .whitespaces))
            } else if trimmed.contains("|"), index < lines.count, let align = delimiter(lines[index]), cells(trimmed).count == align.count {
                flush()
                table = (cells(trimmed), align, [])
                index += 1
            } else if let item = listItem(line) {
                if !paragraph.isEmpty {
                    blocks.append(.paragraph(paragraph.joined(separator: "\n")))
                    paragraph = []
                }
                items.append(item)
            } else if !items.isEmpty, line.first?.isWhitespace == true, let last = items.popLast() {
                items.append(MarkdownListItem(marker: last.marker, depth: last.depth, text: last.text + "\n" + trimmed))
            } else {
                if !items.isEmpty {
                    blocks.append(.list(items))
                    items = []
                }
                paragraph.append(line)
            }
        }
        if let open = fence { blocks.append(.code(language: open.language, text: open.lines.joined(separator: "\n"))) }
        flush()
        return blocks
    }

    nonisolated(unsafe) private static let arrows = /([↩↪])(?![\x{FE0E}\x{FE0F}])/

    public static func inline(_ text: String) -> AttributedString {
        inline(text, docLinks: [:])
    }

    public static func inline(_ text: String, docLinks: [String: String], imageLinks: [String: String] = [:], taskLinks: [String: String] = [:], cardLinks: [String: CardLink] = [:], codeLinks: [String: CodeLink] = [:]) -> AttributedString {
        let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace)
        let text = text.unicodeScalars.contains(where: { $0 == "↩" || $0 == "↪" }) ? text.replacing(arrows) { "\($0.1)\u{FE0E}" } : text
        var content = (try? AttributedString(markdown: text, options: options)) ?? AttributedString(text)
        var linked: [(Range<AttributedString.Index>, URL?)] = []
        for run in content.runs {
            let code = run.inlinePresentationIntent?.contains(.code) == true ? String(content[run.range].characters) : nil
            if let key = run.link?.relativeString ?? code, let path = docLinks[key], let url = MarkdownDocLink.url(path) {
                linked.append((run.range, url))
            } else if let key = run.link?.relativeString ?? code, let path = imageLinks[key], let url = MarkdownImageLink.url(path) {
                linked.append((run.range, url))
            } else if let key = run.link?.relativeString ?? code, let link = codeLinks[key], let url = MarkdownCodeLink.url(link) {
                linked.append((run.range, url))
            } else if let link = run.link, !MarkdownLinkPolicy.allows(link) {
                linked.append((run.range, nil))
            }
        }
        for (range, url) in linked {
            content[range].link = url
        }
        if !taskLinks.isEmpty || !cardLinks.isEmpty {
            let target = { (digits: String) in
                cardLinks[digits].flatMap { MarkdownCardLink.url($0.id) } ?? taskLinks[digits].flatMap { _ in MarkdownTaskLink.url(digits) }
            }
            for (range, url) in numberRanges(content, target) {
                content[range].link = url
            }
        }
        return content
    }

    private static func numberRanges(_ content: AttributedString, _ target: (String) -> URL?) -> [(Range<AttributedString.Index>, URL)] {
        let chars = content.characters
        var found: [(Range<AttributedString.Index>, URL)] = []
        for run in content.runs where run.link == nil && run.inlinePresentationIntent?.contains(.code) != true {
            var index = run.range.lowerBound
            while index < run.range.upperBound {
                guard chars[index] == "#", index == chars.startIndex || !taskWordChar(chars[chars.index(before: index)]) else {
                    index = chars.index(after: index)
                    continue
                }
                var end = chars.index(after: index)
                while end < run.range.upperBound, chars[end].isASCII, chars[end].isNumber {
                    end = chars.index(after: end)
                }
                let digits = String(chars[chars.index(after: index)..<end])
                if !digits.isEmpty, digits.count <= 9, end == chars.endIndex || !taskWordChar(chars[end]), let url = target(digits) {
                    found.append((index..<end, url))
                }
                index = end
            }
        }
        return found
    }

    private static func taskWordChar(_ char: Character) -> Bool {
        char.isLetter || char.isNumber || "_&#/".contains(char)
    }

    private static func fenceMarker(_ line: String) -> String? {
        guard let mark = line.first, mark == "`" || mark == "~" else { return nil }
        let run = line.prefix { $0 == mark }
        return run.count >= 3 ? String(run) : nil
    }

    private static func closesFence(_ line: String, marker: String) -> Bool {
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        return trimmed.count >= marker.count && trimmed.allSatisfy { $0 == marker.first }
    }

    private static func heading(_ line: String) -> MarkdownBlock? {
        let hashes = line.prefix { $0 == "#" }.count
        guard (1...6).contains(hashes) else { return nil }
        let rest = line.dropFirst(hashes)
        guard rest.isEmpty || rest.first == " " else { return nil }
        return .heading(level: hashes, text: rest.trimmingCharacters(in: .whitespaces))
    }

    private static func cells(_ row: String) -> [String] {
        var body = Substring(row)
        if body.hasPrefix("|") { body = body.dropFirst() }
        if body.hasSuffix("|"), !body.hasSuffix("\\|") { body = body.dropLast() }
        var cells: [String] = []
        var cell = ""
        var code = false
        var escaped = false
        for char in body {
            if escaped {
                cell.append(char == "|" ? "|" : "\\\(char)")
                escaped = false
            } else if char == "\\" {
                escaped = true
            } else if char == "`" {
                code.toggle()
                cell.append(char)
            } else if char == "|", !code {
                cells.append(cell.trimmingCharacters(in: .whitespaces))
                cell = ""
            } else {
                cell.append(char)
            }
        }
        if escaped { cell.append("\\") }
        cells.append(cell.trimmingCharacters(in: .whitespaces))
        return cells
    }

    private static func fit(_ row: [String], _ count: Int) -> [String] {
        Array(row.prefix(count)) + Array(repeating: "", count: max(0, count - row.count))
    }

    private static func delimiter(_ line: String) -> [MarkdownAlign]? {
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        guard trimmed.contains("-") else { return nil }
        var align: [MarkdownAlign] = []
        for cell in cells(trimmed) {
            let left = cell.hasPrefix(":")
            let right = cell.hasSuffix(":") && cell.count > 1
            let dashes = cell.dropFirst(left ? 1 : 0).dropLast(right ? 1 : 0)
            guard !dashes.isEmpty, dashes.allSatisfy({ $0 == "-" }) else { return nil }
            align.append(left && right ? .center : left ? .left : right ? .right : .none)
        }
        return align
    }

    private static func listItem(_ line: String) -> MarkdownListItem? {
        let indent = line.prefix { $0 == " " || $0 == "\t" }
        let width = indent.reduce(0) { $0 + ($1 == "\t" ? 4 : 1) }
        let body = line.dropFirst(indent.count)
        let depth = width / 2
        if let first = body.first, "-*+".contains(first), body.dropFirst().first == " " {
            return MarkdownListItem(marker: "•", depth: depth, text: body.dropFirst(2).trimmingCharacters(in: .whitespaces))
        }
        let digits = body.prefix { $0.isASCII && $0.isNumber }
        guard !digits.isEmpty, digits.count <= 9 else { return nil }
        let after = body.dropFirst(digits.count)
        guard let close = after.first, close == "." || close == ")", after.dropFirst().first == " " else { return nil }
        return MarkdownListItem(marker: digits + ".", depth: depth, text: after.dropFirst(2).trimmingCharacters(in: .whitespaces))
    }
}

public enum MarkdownLinkPolicy {
    private static let schemes: Set<String> = ["http", "https", "mailto"]

    public static func allows(_ url: URL) -> Bool {
        url.scheme.map { schemes.contains($0.lowercased()) } ?? false
    }
}

public enum MarkdownDocLink {
    private static let scheme = "clubmate-doc"

    public static func url(_ target: String) -> URL? {
        let parts = target.split(separator: "#", maxSplits: 1, omittingEmptySubsequences: false)
        var components = URLComponents()
        components.scheme = scheme
        components.path = String(parts[0])
        components.fragment = parts.count > 1 ? String(parts[1]) : nil
        return components.url
    }

    public static func target(_ url: URL) -> String? {
        guard url.scheme?.lowercased() == scheme, let components = URLComponents(url: url, resolvingAgainstBaseURL: false), !components.path.isEmpty else { return nil }
        return components.fragment.map { "\(components.path)#\($0)" } ?? components.path
    }
}

public enum MarkdownTaskLink {
    public static let path = "/task/"

    public static func url(_ id: String) -> URL? {
        MarkdownDocLink.url(path + id)
    }

    public static func id(_ target: String) -> Int? {
        guard target.hasPrefix(path), let id = Int(target.dropFirst(path.count)), id > 0 else { return nil }
        return id
    }
}

public struct CardLink: Sendable, Hashable, Decodable {
    public let id: String
    public let title: String

    public init(id: String, title: String) {
        self.id = id
        self.title = title
    }

    init?(_ value: JSONValue?) {
        guard let object = value?.objectValue, let id = object["id"]?.stringValue, !id.isEmpty, let title = object["title"]?.stringValue else { return nil }
        self.init(id: id, title: title)
    }
}

public enum MarkdownCardLink {
    public static let path = "/card/"

    public static func url(_ id: String) -> URL? {
        MarkdownDocLink.url(path + id)
    }

    public static func id(_ target: String) -> String? {
        guard target.hasPrefix(path), target.count > path.count else { return nil }
        return String(target.dropFirst(path.count))
    }
}

public struct CodeLink: Sendable, Hashable {
    public let path: String
    public let line: Int
    public let col: Int

    public init(path: String, line: Int, col: Int = 0) {
        self.path = path
        self.line = line
        self.col = col
    }

    init?(_ value: JSONValue?) {
        guard let object = value?.objectValue, let path = object["path"]?.stringValue, !path.isEmpty, let line = object["line"]?.numberValue, line >= 1, line <= Double(Int32.max) else { return nil }
        let col = object["col"]?.numberValue ?? 0
        self.init(path: path, line: Int(line), col: col >= 1 && col <= Double(Int32.max) ? Int(col) : 0)
    }
}

public enum MarkdownCodeLink {
    private static let scheme = "clubmate-code"

    public static func url(_ link: CodeLink) -> URL? {
        var components = URLComponents()
        components.scheme = scheme
        components.path = link.path
        components.queryItems = [URLQueryItem(name: "line", value: String(link.line))] + (link.col > 0 ? [URLQueryItem(name: "col", value: String(link.col))] : [])
        return components.url
    }

    public static func target(_ url: URL) -> CodeLink? {
        guard url.scheme?.lowercased() == scheme, let components = URLComponents(url: url, resolvingAgainstBaseURL: false), !components.path.isEmpty else { return nil }
        let items = components.queryItems ?? []
        guard let line = items.first(where: { $0.name == "line" })?.value.flatMap(Int.init), line >= 1 else { return nil }
        let col = items.first(where: { $0.name == "col" })?.value.flatMap(Int.init) ?? 0
        return CodeLink(path: components.path, line: line, col: max(col, 0))
    }
}

public enum MarkdownImageLink {
    private static let scheme = "clubmate-image"

    public static func url(_ path: String) -> URL? {
        var components = URLComponents()
        components.scheme = scheme
        components.path = path
        return components.url
    }

    public static func target(_ url: URL) -> String? {
        guard url.scheme?.lowercased() == scheme, let components = URLComponents(url: url, resolvingAgainstBaseURL: false), !components.path.isEmpty else { return nil }
        return components.path
    }
}
