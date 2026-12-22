import Foundation
import Testing
@testable import Torget

@MainActor struct StateTests {
    let defaults: UserDefaults
    let start = Date(timeIntervalSince1970: 1_797_066_000)

    init() throws {
        defaults = try #require(UserDefaults(suiteName: "test-\(UUID().uuidString)"))
    }

    @Test func firstVisitHasNothingNew() {
        let visit = Visit(defaults: defaults)
        visit.resume(now: start)
        #expect(visit.mark == nil)
        #expect(!visit.isNew(.sample(1, firstSeen: start + 10)))
    }

    @Test func returningAfterTheGapMarksNewStories() {
        let visit = Visit(defaults: defaults)
        visit.resume(now: start)
        visit.pause(now: start + 600)
        visit.resume(now: start + 600 + Visit.gap) // not longer than the gap
        #expect(visit.mark == nil)
        visit.pause(now: start + 3000)

        let relaunched = Visit(defaults: defaults)
        relaunched.resume(now: start + 9000)
        #expect(relaunched.mark == start + 3000)
        #expect(relaunched.isNew(.sample(1, firstSeen: start + 3001)))
        #expect(!relaunched.isNew(.sample(2, firstSeen: start + 3000)))
        #expect(!relaunched.isNew(.sample(3)))
    }

    @Test func markAllReadClearsNew() {
        let visit = Visit(defaults: defaults)
        visit.resume(now: start)
        visit.resume(now: start + 9000)
        visit.markAllRead(now: start + 9100)
        #expect(!visit.isNew(.sample(1, firstSeen: start + 9050)))
        #expect(Visit(defaults: defaults).mark == start + 9100)
    }

    @Test func hiddenSitesAreRemembered() {
        let hidden = HiddenSources(defaults: defaults)
        #expect(hidden[shows: "hn"])
        hidden[shows: "hn"] = false
        hidden[shows: "tildes"] = false
        hidden[shows: "tildes"] = true
        #expect(HiddenSources(defaults: defaults).names == ["hn"])
    }

    @Test func readStoriesAreRememberedAndCapped() {
        let read = ReadStories(defaults: defaults)
        for id in 0...Int64(ReadStories.limit) { read.insert(.sample(id)) }
        read.insert(.sample(5))
        read.remove(.sample(6))
        let relaunched = ReadStories(defaults: defaults)
        #expect(!relaunched.contains(.sample(0))) // the oldest was dropped
        #expect(relaunched.contains(.sample(5)))
        #expect(!relaunched.contains(.sample(6)))
        #expect(relaunched.contains(.sample(Int64(ReadStories.limit))))
    }

    @Test func cacheReturnsOnlyTheSameList() async throws {
        let directory = URL.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: directory) }
        let request = FeedRequest(window: .week, hidden: ["hn"])
        await DiskCache(directory: directory).save([.sample(1, firstSeen: start)], for: .hot, request, now: start)

        let cache = DiskCache(directory: directory)
        let saved = try #require(await cache.stories(for: .hot, request))
        #expect(saved.stories == [.sample(1, firstSeen: start)])
        #expect(saved.savedAt == start)
        #expect(await cache.stories(for: .hot, FeedRequest(window: .week))?.savedAt == nil)
        #expect(await cache.stories(for: .hot, FeedRequest(window: .day, hidden: ["hn"]))?.savedAt == nil)
        #expect(await cache.stories(for: .top, request)?.savedAt == nil)
    }
}
