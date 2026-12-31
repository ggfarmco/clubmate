import Foundation

struct FrontReview: Decodable, Equatable, Sendable {
    let worktree: String
    let id: String
    let open: Int?
    let session: String?
}

struct FrontReviews: Equatable, Sendable {
    static let command = "editors.review-front"
    static let topic = "editors.review.current"
    static let sendCommand = "editors.review-send-open"

    private(set) var clock = 0
    private var shown: [String: FrontReview] = [:]
    private var heard: [String: Int] = [:]

    mutating func hear(_ review: FrontReview) {
        clock += 1
        heard[review.worktree] = clock
        shown[review.worktree] = review.id.isEmpty ? nil : review
    }

    mutating func load(_ list: [FrontReview], asked: Int) {
        var next = Dictionary(list.filter { !$0.id.isEmpty }.map { ($0.worktree, $0) }) { _, last in last }
        for (worktree, at) in heard where at > asked { next[worktree] = shown[worktree] }
        shown = next
    }

    func sendable(from session: String) -> FrontReview? {
        shown.values.first { $0.session == session && $0.open ?? 0 > 0 }
    }
}
