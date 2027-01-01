import Foundation

/// The offer to send a screenshot to a new session is for the people who work on Clubmate: it shows only when a workspace has a checkout of it.
public enum ClubmateCheckout {
    public static func folder(in paths: [String]) -> String? {
        paths.first { ($0 as NSString).lastPathComponent.lowercased() == "clubmate" }
    }
}
