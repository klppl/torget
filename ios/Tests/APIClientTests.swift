import Foundation
import Testing
@testable import Torget

/// Answers every request from `respond`, so tests never use the network.
final class StubProtocol: URLProtocol {
    nonisolated(unsafe) static var respond: (URLRequest) throws -> (Int, String) = { _ in (500, "") }

    override static func canInit(with request: URLRequest) -> Bool { true }
    override static func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        do {
            let (status, body) = try Self.respond(request)
            let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }
}

@Suite(.serialized) struct APIClientTests {
    let api: APIClient

    init() {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [StubProtocol.self]
        api = APIClient(baseURL: URL(string: "https://torget.test")!, session: URLSession(configuration: config))
    }

    @Test func decodesListAndSendsParameters() async throws {
        nonisolated(unsafe) var requested: URL?
        StubProtocol.respond = { requested = $0.url; return (200, """
            {"stories":[{"id":1,"title":"Rust 2.0 released","url":"https://example.com/rust","domain":"example.com",
            "self_post":false,"posted_at":"2026-12-12T09:00:00Z","first_seen":null,"sightings":[
            {"source":"hn","url":"https://news.ycombinator.com/item?id=1","points":512,"comments":null,"rank":1,
            "list_size":30,"on_front_page":true,"gain_per_hour":12.5,
            "first_seen":"2026-12-12T10:00:00Z","last_seen":"2026-12-12T11:50:00Z"}]}]}
            """) }
        let stories = try await api.stories(.rising, FeedRequest(window: .week))
        #expect(requested?.absoluteString == "https://torget.test/api/v1/stories?view=rising&t=7d")
        let story = try #require(stories.first)
        #expect(story.postedAt == Date(timeIntervalSince1970: 1_797_066_000))
        #expect(story.firstSeen == nil)
        #expect(story.key == nil)
        #expect(story.sightings[0].points == 512)
        #expect(story.sightings[0].comments == nil)
        #expect(story.sightings[0].onFrontPage)
        #expect(story.sightings[0].history == nil)
    }

    @Test func sendsSearchTextAndHiddenSites() async throws {
        nonisolated(unsafe) var requested: URL?
        StubProtocol.respond = { requested = $0.url; return (200, #"{"stories":[]}"#) }
        _ = try await api.search(SearchRequest(text: "c++ & å", hidden: ["tildes", "hn"]))
        #expect(requested?.absoluteString == "https://torget.test/api/v1/search?q=c%2B%2B%20%26%20%C3%A5&hide=hn,tildes")
    }

    @Test func decodesDetailHistory() async throws {
        StubProtocol.respond = { _ in (200, """
            {"id":3,"title":"Ask","url":"https://tildes.net/x","domain":"","self_post":true,"posted_at":null,
            "first_seen":null,"sightings":[{"source":"tildes","url":"https://tildes.net/x","points":2,"comments":0,
            "rank":null,"list_size":0,"on_front_page":false,"gain_per_hour":0,"first_seen":null,"last_seen":null,
            "history":[{"at":"2026-12-12T09:00:00Z","points":1,"comments":null,"rank":4}]}],"key":"https://tildes.net/x"}
            """) }
        let story = try await api.story(id: 3)
        #expect(story.key == "https://tildes.net/x")
        #expect(story.sightings[0].history?.first?.rank == 4)
    }

    @Test(arguments: [
        (403, "<html>Just a moment…</html>", APIError.status(403)),
        (500, #"{"error":"x"}"#, .status(500)),
        (200, "<html></html>", .unreadable),
    ])
    func reportsBadAnswers(status: Int, body: String, expected: APIError) async {
        StubProtocol.respond = { _ in (status, body) }
        await #expect(throws: expected) { try await api.sources() }
    }

    @Test(arguments: [(URLError.Code.notConnectedToInternet, APIError.offline), (.timedOut, .unreachable)])
    func reportsConnectionProblems(code: URLError.Code, expected: APIError) async {
        StubProtocol.respond = { _ in throw URLError(code) }
        await #expect(throws: expected) { try await api.sources() }
    }

    @Test func onlyOpensWebLinks() {
        #expect(URL(webString: "https://example.com/a") != nil)
        #expect(URL(webString: "javascript:alert(1)") == nil)
        #expect(URL(webString: "mailto:a@example.com") == nil)
        #expect(URL(webString: "") == nil)
    }
}
