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
}
