import Foundation
import Testing
@testable import Torget

@MainActor struct ReadFilterTests {
    let read: ReadStories
    let visit: Visit
    let settings: ReadingSettings
    let filter: ReadFilter
    let start = Date(timeIntervalSince1970: 1_797_066_000)
    let stories = (1...4).map { Story.sample($0) }

    init() throws {
        let defaults = try #require(UserDefaults(suiteName: "test-\(UUID().uuidString)"))
        read = ReadStories(defaults: defaults)
        visit = Visit(defaults: defaults)
        settings = ReadingSettings(defaults: defaults)
        settings.hidesRead = true
        filter = ReadFilter(read: read, visit: visit, settings: settings)
    }

    var visible: [Int64] { filter.visible(stories).map(\.id) }

    /// As when a row is tapped.
    func open(_ story: Story) {
        filter.opened(story)
        read.insert(story)
    }

    @Test func readStoriesAreLeftOutOnlyWhenHiding() {
        read.insert(stories[1])
        #expect(visible == [1, 3, 4])
        settings.hidesRead = false
        #expect(visible == [1, 2, 3, 4])
    }

    @Test func openedStoryStaysUntilTheListRefreshes() {
        open(stories[0])
        #expect(visible == [1, 2, 3, 4])
        filter.returnedToList()
        #expect(visible == [1, 2, 3, 4])
        filter.refreshed()
        #expect(visible == [2, 3, 4])
    }

    @Test func refreshWhileReadingKeepsOnlyTheOpenStory() {
        open(stories[0])
        filter.returnedToList()
        open(stories[1])
        filter.refreshed()
        #expect(visible == [2, 3, 4])
        filter.returnedToList()
        #expect(visible == [2, 3, 4])
        filter.refreshed()
        #expect(visible == [3, 4])
    }

    @Test func storyOpenedInOneListIsLeftOutOfTheOthers() {
        let other = ReadFilter(read: read, visit: visit, settings: settings)
        open(stories[0])
        #expect(other.visible(stories).map(\.id) == [2, 3, 4])
    }

    @Test func markedStoryLeavesAtOnceAndCanBeUndone() {
        filter.toggleRead(stories[2])
        #expect(visible == [1, 2, 4])
        #expect(filter.offer != nil)
        filter.undo()
        #expect(visible == [1, 2, 3, 4])
        #expect(filter.offer == nil)
        #expect(!read.contains(stories[2]))
    }

    @Test func openedStoryMarkedUnreadAndReadAgainLeavesAtOnce() {
        open(stories[0])
        filter.toggleRead(stories[0])
        #expect(!read.contains(stories[0]))
        #expect(filter.offer == nil)
        filter.toggleRead(stories[0])
        #expect(visible == [2, 3, 4])
    }

    @Test func nothingToUndoWhenTheStoryStays() {
        settings.hidesRead = false
        filter.toggleRead(stories[0])
        #expect(filter.offer == nil)
        settings.hidesRead = true
        filter.showRead()
        filter.toggleRead(stories[1])
        #expect(filter.offer == nil)
        #expect(visible == [1, 2, 3, 4])
    }

    @Test func showingForNowEndsAtRefreshAndLeavesTheSetting() {
        read.insert(stories)
        #expect(visible.isEmpty)
        filter.showRead()
        #expect(visible == [1, 2, 3, 4])
        filter.refreshed()
        #expect(visible.isEmpty)
        #expect(settings.hidesRead)
    }

    @Test func hidingAgainAlsoHidesOpenedStories() {
        filter.showRead()
        open(stories[0])
        filter.hideRead()
        #expect(visible == [2, 3, 4])
    }

    @Test func undoingMarkAllReadRestoresStoriesAndLabels() throws {
        visit.resume(now: start)
        visit.resume(now: start + 9000)
        let new = Story.sample(9, firstSeen: start + 8000)
        read.insert(stories[1])
        open(stories[0])
        filter.returnedToList()

        filter.markAllRead(stories + [new])
        #expect(filter.visible(stories + [new]).isEmpty)
        #expect(!visit.isNew(new))

        filter.undo()
        #expect(visit.mark == start)
        #expect(visit.isNew(new))
        #expect(!read.contains(new))
        #expect(read.contains(stories[0])) // was read before
        #expect(read.contains(stories[1]))
        #expect(visible == [1, 3, 4]) // the opened one is still in the list
    }

    @Test func markAllReadCanBeUndoneWithoutHiding() {
        settings.hidesRead = false
        filter.markAllRead(stories)
        #expect(stories.allSatisfy(read.contains))
        filter.undo()
        #expect(!stories.contains(where: read.contains))
    }

    @Test func dismissedOfferUndoesNothing() {
        filter.toggleRead(stories[0])
        filter.dismissOffer()
        filter.undo()
        #expect(read.contains(stories[0]))
    }
}
