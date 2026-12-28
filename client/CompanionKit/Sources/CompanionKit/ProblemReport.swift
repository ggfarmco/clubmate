import Foundation

public struct ReportFile: Codable, Sendable, Equatable, Identifiable {
    public let name: String
    public let data: Data
    public var checked: Bool
    public let note: String?

    public init(name: String, data: Data, checked: Bool = true, note: String? = nil) {
        self.name = name
        self.data = data
        self.checked = checked
        self.note = note
    }

    public var id: String { name }
}

public enum ProblemReport {
    public static let maxFileBytes = 11 << 20
    public static let maxTextBytes = 20 << 10
    public static let outboxNote = "contains what you typed"
    public static let macFiles = ["info.json", "logs/core.log", "logs/plugins/*.log", "plugins.json"]
    public static let screenshotName = "phone/screenshot.jpg"

    public static var appVersion: String {
        [Bundle.main.infoDictionary?["CFBundleShortVersionString"], Bundle.main.infoDictionary?["CFBundleVersion"]].compactMap { $0 as? String }.joined(separator: "+")
    }

    @MainActor
    public static func files(connection: ComputerConnection, device: DeviceIdentity, appVersion: String, screenshot: Data?) -> [ReportFile] {
        let computer = connection.computer
        let info = Info(app: appVersion, os: ProcessInfo.processInfo.operatingSystemVersionString, model: device.model, mac: Info.Mac(name: computer.name, colour: computer.colour, port: computer.port, state: connection.presence, version: connection.hello?.version))
        var files = [
            ReportFile(name: "phone/info.json", data: encode(info)),
            ReportFile(name: "phone/events.log", data: Data(connection.events.text.utf8)),
            ReportFile(name: "phone/connection.log", data: Data(connection.log.text.utf8)),
        ]
        if let screenshot { files.append(ReportFile(name: screenshotName, data: screenshot)) }
        return files
    }

    public static func size(_ files: [ReportFile]) -> Int {
        files.filter(\.checked).reduce(0) { $0 + $1.data.count }
    }

    public static func tooBig(_ files: [ReportFile]) -> Bool {
        size(files) > maxFileBytes
    }

    private struct Info: Encodable {
        struct Mac: Encodable {
            let name: String
            let colour: String?
            let port: Int
            let state: String
            let version: String?
        }

        let app: String
        let os: String
        let model: String
        let mac: Mac
    }

    private static func encode(_ value: some Encodable) -> Data {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        return (try? encoder.encode(value)) ?? Data()
    }
}

public struct ReportDraft: Codable, Equatable, Sendable {
    public let id: String
    public let text: String
    public let files: [ReportFile]
    public let mac: Bool

    public init(text: String, files: [ReportFile], mac: Bool) {
        id = UUID().uuidString
        self.text = text
        self.files = files
        self.mac = mac
    }
}

@MainActor
public final class ReportDrafts {
    private let folder: URL?
    private var memory: [String: ReportDraft] = [:]
    init(folder: URL?) { self.folder = folder }

    private func url(_ id: String) -> URL? {
        folder?.appendingPathComponent(Data(id.utf8).base64EncodedString().replacingOccurrences(of: "/", with: "_") + ".json")
    }

    public func load(_ computer: String) throws -> ReportDraft? {
        guard let file = url(computer) else { return memory[computer] }
        do { return try JSONDecoder().decode(ReportDraft.self, from: Data(contentsOf: file)) }
        catch let error as CocoaError where error.code == .fileReadNoSuchFile { return nil }
    }

    @discardableResult
    public func save(_ draft: ReportDraft, for computer: String) throws -> ReportDraft {
        if let prior = try load(computer), prior.text == draft.text, prior.files == draft.files, prior.mac == draft.mac { return prior }
        guard let file = url(computer), let folder else { memory[computer] = draft; return draft }
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try JSONEncoder().encode(draft).write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        return draft
    }

    func clear(_ computer: String, matching id: String? = nil) throws {
        if let id, try load(computer)?.id != id { return }
        memory[computer] = nil
        guard let file = url(computer) else { return }
        do { try FileManager.default.removeItem(at: file) }
        catch let error as CocoaError where error.code == .fileNoSuchFile {}
    }
}
