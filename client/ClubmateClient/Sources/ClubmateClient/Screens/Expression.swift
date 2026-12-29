import Foundation

import ClubmateProtocol

struct ExpressionScope {
    var state: [String: JSONValue] = [:]
    var env = ScreenEnv(idiom: "", width: "", input: "")
    var fields: (String) -> JSONValue? = { _ in nil }
    var item: [String: JSONValue] = [:]
    var now: Date?
}

public struct Expression: Sendable, Equatable {
    public static let operations = 1
    public static let functions = ["field": 1, "len": 1, "empty": 1, "contains": 1, "trim": 1, "coalesce": 1, "format": 1, "plural": 1, "elapsed": 1, "ago": 1]

    private static let maxDepth = 16
    private static let maxNodes = 64
    private static let binary: Set<String> = ["&&", "||", "==", "!=", "<", "<=", ">", ">=", "+", "-"]
    private static let arguments = ["field": 1, "len": 1, "empty": 1, "contains": 2, "trim": 1, "coalesce": 2, "format": 1, "plural": 3, "elapsed": 1, "ago": 1]

    private indirect enum Term: Sendable, Equatable {
        case literal(JSONValue)
        case state(String)
        case env(String)
        case item(String)
        case call(String, [Term])
    }

    let ticks: Bool
    private let root: Term

    init?(_ ast: JSONValue) {
        var count = 0
        var ticks = false
        guard let root = Self.read(ast, depth: 1, count: &count, ticks: &ticks) else { return nil }
        self.root = root
        self.ticks = ticks
    }

    private static func read(_ value: JSONValue, depth: Int, count: inout Int, ticks: inout Bool) -> Term? {
        count += 1
        guard depth <= maxDepth, count <= maxNodes else { return nil }
        guard case .array(let parts) = value else {
            if case .object = value { return nil }
            return .literal(value)
        }
        guard let op = parts.first?.stringValue else { return nil }
        let rest = parts.dropFirst()
        switch op {
        case "$", "env", "item":
            guard rest.count == 1, let name = rest.first?.stringValue, isName(name) else { return nil }
            if op == "env" { return ["width", "input", "idiom"].contains(name) ? .env(name) : nil }
            return op == "item" ? .item(name) : .state(name)
        case "lit":
            guard rest.count == 1, let value = rest.first else { return nil }
            return .literal(value)
        default:
            break
        }
        var terms: [Term] = []
        for part in rest {
            guard let term = read(part, depth: depth + 1, count: &count, ticks: &ticks) else { return nil }
            terms.append(term)
        }
        if let wanted = arguments[op] {
            guard terms.count == wanted || op == "format" && terms.count > wanted else { return nil }
            if op == "field" {
                guard case .literal(.string(let id)) = terms[0], !id.isEmpty else { return nil }
            }
            ticks = ticks || op == "elapsed" || op == "ago"
        } else {
            let wanted = op == "!" || op == "neg" ? 1 : op == "?" ? 3 : binary.contains(op) ? 2 : -1
            guard terms.count == wanted else { return nil }
        }
        return .call(op, terms)
    }

    private static func isName(_ text: String) -> Bool {
        guard let first = text.utf8.first, !(48...57).contains(first) else { return false }
        return text.utf8.allSatisfy { $0 == 95 || (48...57).contains($0) || (65...90).contains($0) || (97...122).contains($0) }
    }

    func value(in scope: ExpressionScope) -> JSONValue {
        Self.eval(root, scope)
    }

    private static func eval(_ term: Term, _ scope: ExpressionScope) -> JSONValue {
        switch term {
        case .literal(let value): return value
        case .state(let name): return scope.state[name] ?? .null
        case .item(let name): return scope.item[name] ?? .null
        case .env(let name):
            let value = name == "width" ? scope.env.width : name == "input" ? scope.env.input : scope.env.idiom
            return value.isEmpty ? .null : .string(value)
        case .call(let op, let terms):
            return call(op, terms, scope)
        }
    }

    private static func call(_ op: String, _ terms: [Term], _ scope: ExpressionScope) -> JSONValue {
        let first = eval(terms[0], scope)
        switch op {
        case "!": return first.boolValue.map { .bool(!$0) } ?? .null
        case "neg": return finite(first.numberValue.map { -$0 })
        case "&&", "||":
            guard let left = first.boolValue else { return .null }
            if left == (op == "||") { return first }
            return eval(terms[1], scope).boolValue.map(JSONValue.bool) ?? .null
        case "?":
            guard let condition = first.boolValue else { return .null }
            return eval(terms[condition ? 1 : 2], scope)
        case "field": return first.stringValue.flatMap(scope.fields) ?? .null
        case "len": return length(first)
        case "empty": return .bool(isEmpty(first))
        case "trim": return first.stringValue.map { .string(trimmed($0)) } ?? .null
        case "elapsed": return age(first, scope.now).map { .string(clock($0)) } ?? .null
        case "ago": return age(first, scope.now).map { .string(short($0)) } ?? .null
        case "coalesce": return first.isNull ? eval(terms[1], scope) : first
        case "contains": return contains(first, eval(terms[1], scope))
        case "format": return format(first, terms.dropFirst().map { eval($0, scope) })
        case "plural":
            guard let count = first.numberValue, let one = eval(terms[1], scope).stringValue, let other = eval(terms[2], scope).stringValue else { return .null }
            return .string(count == 1 ? one : other)
        default: return compare(op, first, eval(terms[1], scope))
        }
    }

    private static func compare(_ op: String, _ left: JSONValue, _ right: JSONValue) -> JSONValue {
        switch op {
        case "==": return same(left, right).map(JSONValue.bool) ?? .null
        case "!=": return same(left, right).map { .bool(!$0) } ?? .null
        default: break
        }
        if op == "+", let left = left.stringValue, let right = right.stringValue { return .string(left + right) }
        guard let left = left.numberValue, let right = right.numberValue else { return .null }
        switch op {
        case "<": return .bool(left < right)
        case "<=": return .bool(left <= right)
        case ">": return .bool(left > right)
        case ">=": return .bool(left >= right)
        case "+": return finite(left + right)
        default: return finite(left - right)
        }
    }

    private static func same(_ left: JSONValue, _ right: JSONValue) -> Bool? {
        switch (left, right) {
        case (.null, .null): true
        case (.bool(let left), .bool(let right)): left == right
        case (.number(let left), .number(let right)): left == right
        case (.string(let left), .string(let right)): left.utf8.elementsEqual(right.utf8)
        case (.array, .array), (.object, .object): nil
        default: false
        }
    }

    private static func finite(_ value: Double?) -> JSONValue {
        value.flatMap { $0.isFinite ? .number($0) : nil } ?? .null
    }

    private static func length(_ value: JSONValue) -> JSONValue {
        switch value {
        case .string(let text): .number(Double(text.unicodeScalars.count))
        case .array(let items): .number(Double(items.count))
        default: .null
        }
    }

    private static func isEmpty(_ value: JSONValue) -> Bool {
        switch value {
        case .null: true
        case .string(let text): text.isEmpty
        case .array(let items): items.isEmpty
        default: false
        }
    }

    private static func contains(_ whole: JSONValue, _ part: JSONValue) -> JSONValue {
        switch whole {
        case .string(let text):
            guard let part = part.stringValue else { return .null }
            return .bool(part.isEmpty || !Array(text.utf8).ranges(of: Array(part.utf8)).isEmpty)
        case .array(let items): return .bool(items.contains { same($0, part) == true })
        default: return .null
        }
    }

    private static func trimmed(_ text: String) -> String {
        let scalars = text.unicodeScalars
        guard let from = scalars.firstIndex(where: { !$0.properties.isWhitespace }), let to = scalars.lastIndex(where: { !$0.properties.isWhitespace }) else { return "" }
        return String(scalars[from...to])
    }

    private static func format(_ pattern: JSONValue, _ values: [JSONValue]) -> JSONValue {
        guard let pattern = pattern.stringValue.map({ Array($0.utf8) }) else { return .null }
        var out: [UInt8] = []
        var at = 0
        while at < pattern.count {
            var end = at + 1
            while pattern[at] == UInt8(ascii: "{"), end < pattern.count, (48...57).contains(pattern[end]) { end += 1 }
            guard end > at + 1, end < pattern.count, pattern[end] == UInt8(ascii: "}") else {
                out.append(pattern[at])
                at += 1
                continue
            }
            guard let index = Int(String(decoding: pattern[(at + 1)..<end], as: UTF8.self)), values.indices.contains(index), let text = text(values[index]) else { return .null }
            out += text.utf8
            at = end + 1
        }
        return .string(String(decoding: out, as: UTF8.self))
    }

    static func text(_ value: JSONValue) -> String? {
        switch value {
        case .null: ""
        case .string(let text): text
        case .bool(let on): on ? "true" : "false"
        case .number(let number): decimal(number)
        case .array, .object: nil
        }
    }

    static func decimal(_ number: Double) -> String {
        guard number != 0 else { return "0" }
        let parts = "\(number.magnitude)".split(separator: "e")
        let mantissa = parts[0].split(separator: ".")
        let fraction = mantissa.count > 1 && mantissa[1] != "0" ? mantissa[1] : ""
        var digits = String(mantissa[0] + fraction)
        var point = mantissa[0].count + (parts.count > 1 ? Int(parts[1]) ?? 0 : 0)
        while digits.count > 1, digits.first == "0" {
            digits.removeFirst()
            point -= 1
        }
        while digits.count > 1, digits.last == "0" { digits.removeLast() }
        let sign = number < 0 ? "-" : ""
        if (1e-6..<1e21).contains(number.magnitude) {
            if point <= 0 { return sign + "0." + String(repeating: "0", count: -point) + digits }
            if point >= digits.count { return sign + digits + String(repeating: "0", count: point - digits.count) }
            return sign + digits.prefix(point) + "." + digits.dropFirst(point)
        }
        let exponent = point - 1
        return sign + digits.prefix(1) + (digits.count > 1 ? "." + digits.dropFirst() : "") + (exponent < 0 ? "e-" : "e+") + "\(abs(exponent))"
    }

    private static func age(_ value: JSONValue, _ now: Date?) -> Int? {
        guard let now else { return nil }
        let time: Date
        switch value {
        case .number(let seconds) where seconds.magnitude <= 253_402_300_799: time = Date(timeIntervalSince1970: seconds)
        case .string(let text):
            guard let date = Date.parseRFC3339(text) else { return nil }
            time = date
        default: return nil
        }
        return Int(min(max(now.timeIntervalSince(time), 0), 1e10))
    }

    private static func clock(_ seconds: Int) -> String {
        let two = { (value: Int) in value < 10 ? "0\(value)" : "\(value)" }
        let (hours, minutes) = (seconds / 3600, seconds / 60 % 60)
        return hours > 0 ? "\(hours):\(two(minutes)):\(two(seconds % 60))" : "\(minutes):\(two(seconds % 60))"
    }

    private static func short(_ seconds: Int) -> String {
        ShortAge.since(Date(timeIntervalSince1970: 0), now: Date(timeIntervalSince1970: Double(seconds)))
    }
}
