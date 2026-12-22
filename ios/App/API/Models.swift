import Foundation

struct StoryList: Decodable, Sendable {
    let stories: [Story]
}

/// One deduplicated story. `key` and the sightings' `history` are only there
/// when it was fetched on its own.
struct Story: Decodable, Sendable, Hashable, Identifiable {
    let id: Int64
    let title: String
    let url: String
    let domain: String
    let selfPost: Bool
    let postedAt: Date?
    let firstSeen: Date?
    let sightings: [Sighting]
    let key: String?

    var link: URL? { URL(webString: url) }
}

/// One appearance of a story on one site. Missing numbers are unknown.
struct Sighting: Decodable, Sendable, Hashable {
    let source: String
    let url: String
    let points: Int?
    let comments: Int?
    let rank: Int?
    let listSize: Int
    let onFrontPage: Bool
    let gainPerHour: Double
    let history: [HistoryPoint]?

    var link: URL? { URL(webString: url) }
}

struct HistoryPoint: Decodable, Sendable, Hashable {
    let at: Date
    let points: Int?
    let comments: Int?
    let rank: Int?
}

struct SourceList: Decodable, Sendable {
    let sources: [Source]
}

struct Source: Decodable, Sendable, Hashable {
    let name: String
    let label: String
    let short: String
}

extension URL {
    /// A http(s) URL, or nil. SFSafariViewController crashes on other schemes.
    init?(webString: String) {
        guard let url = URL(string: webString), let scheme = url.scheme?.lowercased(),
              ["http", "https"].contains(scheme), url.host() != nil else { return nil }
        self = url
    }
}
