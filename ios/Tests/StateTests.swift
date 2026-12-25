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

    @Test func markingManyStoriesSavesOnce() {
        let counting = CountingDefaults(suiteName: "test-\(UUID().uuidString)")!
        let read = ReadStories(defaults: counting)
        let stories = (1...50).map { Story.sample($0) }
        read.insert(stories)
        #expect(counting.writes == 1)
        read.insert(stories) // nothing new to save
        #expect(counting.writes == 1)
        let relaunched = ReadStories(defaults: counting)
        #expect(stories.allSatisfy(relaunched.contains))
    }

    @Test func undoBringsBackWhatTheLimitDropped() {
        let read = ReadStories(defaults: defaults)
        read.insert((1...Int64(ReadStories.limit)).map { .sample($0) })
        let change = read.insert([.sample(3), .sample(9001), .sample(9002)])
        #expect(!read.contains(.sample(1)))
        #expect(!read.contains(.sample(2)))
        #expect(read.contains(.sample(3)))
        read.undo(change)
        let relaunched = ReadStories(defaults: defaults)
        #expect(relaunched.contains(.sample(1)))
        #expect(relaunched.contains(.sample(2)))
        #expect(relaunched.contains(.sample(3))) // was read before
        #expect(!relaunched.contains(.sample(9001)))
    }

    @Test func undoKeepsWhatWasReadSince() {
        let read = ReadStories(defaults: defaults)
        let change = read.insert([.sample(1)])
        read.insert(.sample(2))
        read.undo(change)
        #expect(!read.contains(.sample(1)))
        #expect(read.contains(.sample(2)))
    }

    @Test func hidingReadStoriesIsOffAtFirstAndRemembered() {
        let settings = ReadingSettings(defaults: defaults)
        #expect(!settings.hidesRead)
        settings.hidesRead = true
        #expect(ReadingSettings(defaults: defaults).hidesRead)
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

/// Counts the writes.
private final class CountingDefaults: UserDefaults, @unchecked Sendable { // used from one test only
    private(set) var writes = 0

    override func set(_ value: Any?, forKey defaultName: String) {
        writes += 1
        super.set(value, forKey: defaultName)
    }
}
