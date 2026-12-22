import Foundation

/// Reads Torget's JSON API. URLSession's cache handles the ETags.
struct APIClient: Sendable {
    let baseURL: URL
    var session = URLSession.shared

    static var live: APIClient {
        #if DEBUG
        if let override = ProcessInfo.processInfo.environment["TORGET_API_URL"], let url = URL(webString: override) {
            return APIClient(baseURL: url)
        }
        #endif
        guard let value = Bundle.main.object(forInfoDictionaryKey: "TorgetAPIURL") as? String,
              let url = URL(webString: value) else {
            preconditionFailure("TorgetAPIURL is missing from Info.plist")
        }
        return APIClient(baseURL: url)
    }

    func stories(_ feed: Feed, _ request: FeedRequest) async throws -> [Story] {
        let list: StoryList = try await get("stories", query: [
            URLQueryItem(name: "view", value: feed.rawValue),
            URLQueryItem(name: "t", value: request.window.rawValue),
        ] + hide(request.hidden))
        return list.stories
    }

    func search(_ request: SearchRequest) async throws -> [Story] {
        let list: StoryList = try await get("search", query: [
            URLQueryItem(name: "q", value: request.text),
        ] + hide(request.hidden))
        return list.stories
    }

    func story(id: Int64) async throws -> Story {
        try await get("stories/\(id)")
    }

    func sources() async throws -> [Source] {
        let list: SourceList = try await get("sources")
        return list.sources
    }

    private func hide(_ names: Set<String>) -> [URLQueryItem] {
        names.isEmpty ? [] : [URLQueryItem(name: "hide", value: names.sorted().joined(separator: ","))]
    }

    private func get<T: Decodable>(_ path: String, query: [URLQueryItem] = []) async throws -> T {
        var url = baseURL.appending(path: "api/v1/\(path)").appending(queryItems: query)
        // URLComponents leaves "+" alone, but the server reads it as a space.
        if let encoded = url.query(percentEncoded: true)?.replacing("+", with: "%2B"),
           var parts = URLComponents(url: url, resolvingAgainstBaseURL: false) {
            parts.percentEncodedQuery = encoded
            url = parts.url ?? url
        }
        var request = URLRequest(url: url)
        request.timeoutInterval = 20
        let data: Data, response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch let error as URLError {
            switch error.code {
            case .cancelled: throw CancellationError()
            case .notConnectedToInternet, .dataNotAllowed: throw APIError.offline
            default: throw APIError.unreachable
            }
        }
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard status == 200 else { throw APIError.status(status) }
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        decoder.dateDecodingStrategy = .iso8601
        do {
            return try decoder.decode(T.self, from: data)
        } catch {
            throw APIError.unreadable
        }
    }
}

enum APIError: LocalizedError, Equatable {
    case offline, unreachable, unreadable
    case status(Int)

    var errorDescription: String? {
        switch self {
        case .offline: "You’re offline. Connect to the internet and try again."
        case .unreachable: "Torget’s server didn’t answer. Try again in a moment."
        case .unreadable: "Torget’s server sent something this version of the app can’t read."
        case .status(403): "Torget’s server refused the connection. If you use a VPN, try without it."
        case .status(404): "This story is no longer on Torget. Old stories are removed after a while."
        case .status(let code): "Torget’s server answered with an error (\(code)). Try again in a moment."
        }
    }
}
