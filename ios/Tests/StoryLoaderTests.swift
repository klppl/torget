import Foundation
import Testing
@testable import Torget

@MainActor struct StoryLoaderTests {
    /// What the next load does, and what was asked for.
    @MainActor final class Server {
        var result: Result<[Story], any Error> = .success([])
        var calls: [String] = []
    }

    let server = Server()
    let start = Date(timeIntervalSince1970: 1_797_066_000)

    func makeLoader() -> StoryLoader<String> {
        let server = server
        return StoryLoader { request in
            try await MainActor.run {
                server.calls.append(request)
                return try server.result.get()
            }
        }
    }

    @Test func reloadsOnlyWhenOldOrChanged() async {
        let loader = makeLoader()
        await loader.loadIfNeeded("a", now: start)
        await loader.loadIfNeeded("a", now: start + 60)
        #expect(server.calls == ["a"])
        await loader.loadIfNeeded("a", now: start + 300)
        #expect(server.calls == ["a", "a"])
        await loader.loadIfNeeded("b", now: start + 300)
        #expect(server.calls == ["a", "a", "b"])
    }

    @Test func failedReloadKeepsStories() async {
        let loader = makeLoader()
        server.result = .success([.sample(1)])
        await loader.reload("a")
        server.result = .failure(APIError.offline)
        await loader.reload("a")
        #expect(loader.stories?.map(\.id) == [1])
        #expect(loader.errorMessage == APIError.offline.errorDescription)
        server.result = .success([.sample(2)])
        await loader.reload("a")
        #expect(loader.stories?.map(\.id) == [2])
        #expect(loader.errorMessage == nil)
    }

    @Test func savedCopyIsUsedUntilTheServerAnswers() async {
        let server = server, saved = start - 9000
        let loader = StoryLoader<String> { _ in
            try await MainActor.run { try server.result.get() }
        } restore: { request in
            request == "a" ? ([.sample(7)], saved) : nil
        }
        server.result = .failure(APIError.offline)
        await loader.loadIfNeeded("a", now: start)
        #expect(loader.stories?.map(\.id) == [7])
        #expect(loader.loadedAt == saved)
        #expect(loader.errorMessage != nil)

        await loader.loadIfNeeded("b", now: start) // nothing saved for this one
        #expect(loader.stories == nil)

        await loader.loadIfNeeded("a", now: start)
        server.result = .success([.sample(8)])
        await loader.loadIfNeeded("a", now: start) // retries at once, however fresh the copy
        #expect(loader.stories?.map(\.id) == [8])
        #expect(loader.loadedAt == start)
        #expect(loader.errorMessage == nil)
    }

    @Test func newRequestDoesNotShowOldStories() async {
        let loader = makeLoader()
        server.result = .success([.sample(1)])
        await loader.reload("a")
        server.result = .failure(APIError.unreachable)
        await loader.loadIfNeeded("b")
        #expect(loader.stories == nil)
        #expect(loader.errorMessage != nil)
    }

    @Test func slowAnswerToAnOldRequestIsDropped() async {
        let (gate, release) = AsyncStream<Void>.makeStream()
        let loader = StoryLoader<String> { request in
            if request == "slow" { for await _ in gate { break } }
            return [.sample(request == "slow" ? 1 : 2)]
        }
        let slow = Task { await loader.reload("slow") }
        await Task.yield()
        await loader.reload("fast")
        release.yield()
        await slow.value
        #expect(loader.stories?.map(\.id) == [2])
    }

    @Test func cancellationIsNotAnError() async {
        let loader = makeLoader()
        server.result = .failure(CancellationError())
        await loader.reload("a")
        #expect(loader.errorMessage == nil)
    }

    @Test func clearForgetsTheRequest() async {
        let loader = makeLoader()
        server.result = .success([.sample(1)])
        await loader.reload("a", now: start)
        loader.clear()
        #expect(loader.stories == nil)
        await loader.loadIfNeeded("a", now: start)
        #expect(server.calls.count == 2)
    }
}

extension Story {
    static func sample(_ id: Int64, firstSeen: Date? = nil) -> Story {
        Story(id: id, title: "Story \(id)", url: "https://example.com/\(id)", domain: "example.com", selfPost: false,
              postedAt: nil, firstSeen: firstSeen, sightings: [], key: nil)
    }
}
