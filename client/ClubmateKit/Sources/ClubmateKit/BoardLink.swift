import Foundation

public enum BoardLink {
    public static let command = "factory.team-link"
    static let schemes = ["clubmate", "clubmate-dev"]
    static let host = "board"
    static let longest = 2048

    public static func invocation(for url: URL) -> CommandInvocation? {
        guard let scheme = url.scheme?.lowercased(), schemes.contains(scheme), url.host()?.lowercased() == host else { return nil }
        let link = "clubmate" + url.absoluteString.dropFirst(scheme.count)
        guard link.utf8.count <= longest else { return nil }
        return CommandInvocation(id: command, args: .object(["link": .string(link)]))
    }
}
