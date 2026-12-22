import Foundation
import Testing
@testable import Torget

@MainActor struct FeedModelTests {
    /// What the next load does, and which windows were asked for.
    @MainActor final class Server {
        var result: Result<[Story], any Error> = .success([])
        var calls: [TimeWindow] = []
    }

    let server = Server()
    let start = Date(timeIntervalSince1970: 1_797_066_000)

    func makeModel() -> FeedModel {
        let server = server
        return FeedModel(window: .twoDays) { window in
            try await MainActor.run {
                server.calls.append(window)
                return try server.result.get()
            }
        }
    }

    func story(_ id: Int64) -> Story {
        Story(id: id, title: "Story \(id)", url: "https://example.com/\(id)", domain: "example.com", selfPost: false,
              postedAt: nil, firstSeen: nil, sightings: [], key: nil)
    }

    @Test func reloadsOnlyWhenOldOrChanged() async {
        let model = makeModel()
        await model.loadIfNeeded(now: start)
        await model.loadIfNeeded(now: start + 60)
        #expect(server.calls == [.twoDays])
        await model.loadIfNeeded(now: start + FeedModel.maxAge)
        #expect(server.calls == [.twoDays, .twoDays])
        model.window = .week
        await model.loadIfNeeded(now: start + FeedModel.maxAge)
        #expect(server.calls.last == .week)
    }

    @Test func failedReloadKeepsStories() async {
        let model = makeModel()
        server.result = .success([story(1)])
        await model.reload()
        server.result = .failure(APIError.offline)
        await model.reload()
        #expect(model.stories?.map(\.id) == [1])
        #expect(model.errorMessage == APIError.offline.errorDescription)
        server.result = .success([story(2)])
        await model.reload()
        #expect(model.stories?.map(\.id) == [2])
        #expect(model.errorMessage == nil)
    }

    @Test func newWindowDoesNotShowOldStories() async {
        let model = makeModel()
        server.result = .success([story(1)])
        await model.reload()
        model.window = .day
        server.result = .failure(APIError.unreachable)
        await model.loadIfNeeded()
        #expect(model.stories == nil)
        #expect(model.errorMessage != nil)
    }

    @Test func cancellationIsNotAnError() async {
        let model = makeModel()
        server.result = .failure(CancellationError())
        await model.reload()
        #expect(model.errorMessage == nil)
    }
}
