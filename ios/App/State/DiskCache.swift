import Foundation

/// Last known answers, for when the server can't be reached. Lives in the
/// caches folder, so iOS may clear it when space runs low.
actor DiskCache {
    static let shared = DiskCache(directory: .cachesDirectory.appending(path: "offline"))

    private let directory: URL

    init(directory: URL) {
        self.directory = directory
    }

    /// Failing to save only costs the offline copy.
    func save<T: Encodable & Sendable>(_ value: T, as name: String) {
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try? JSONEncoder().encode(value).write(to: file(name), options: .atomic)
    }

    /// Nil when there is none, or it was written by a version with other fields.
    func load<T: Decodable & Sendable>(_ type: T.Type, named name: String) -> T? {
        guard let data = try? Data(contentsOf: file(name)) else { return nil }
        return try? JSONDecoder().decode(type, from: data)
    }

    private func file(_ name: String) -> URL { directory.appending(path: "\(name).json") }
}

/// A list as it was, with the request it answered.
struct SavedStories: Codable, Sendable {
    let request: FeedRequest
    let savedAt: Date
    let stories: [Story]
}

extension DiskCache {
    func save(_ stories: [Story], for feed: Feed, _ request: FeedRequest, now: Date = .now) {
        save(SavedStories(request: request, savedAt: now, stories: stories), as: name(feed, request))
    }

    /// Only a copy with the same hidden sites: another would show the wrong stories.
    func stories(for feed: Feed, _ request: FeedRequest) -> SavedStories? {
        guard let saved = load(SavedStories.self, named: name(feed, request)), saved.request == request else { return nil }
        return saved
    }

    private func name(_ feed: Feed, _ request: FeedRequest) -> String { "\(feed.rawValue)-\(request.window.rawValue)" }
}
