import Foundation
import Testing
@testable import Torget

@MainActor struct ReadFilterTests {
    let read: ReadStories
    let settings: ReadingSettings
    let filter: ReadFilter
    let stories = (1...4).map { Story.sample($0) }

    init() throws {
        let defaults = try #require(UserDefaults(suiteName: "test-\(UUID().uuidString)"))
        read = ReadStories(defaults: defaults)
        settings = ReadingSettings(defaults: defaults)
        settings.hidesRead = true
        filter = ReadFilter(read: read, settings: settings)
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
        let other = ReadFilter(read: read, settings: settings)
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

    /// As when a person scrolls until the first `count` stories are off the top.
    func scroll(past count: Int, seeing seen: Int = 4) {
        stories.prefix(seen).forEach(filter.appeared)
        filter.isScrolling = true
        filter.scrolledPast(stories[count - 1], in: stories)
        filter.isScrolling = false
    }

    @Test func scrolledPastStoriesAreReadAndStayUntilTheListRefreshes() {
        scroll(past: 2) // the first one was skipped by a fast scroll
        #expect(stories.map(read.contains) == [true, true, false, false])
        #expect(visible == [1, 2, 3, 4])
        #expect(filter.offer == nil)
        #expect(filter.refreshed())
        #expect(visible == [3, 4])
        #expect(!filter.refreshed()) // nothing more left
    }

    @Test func storiesThatWereNeverOnScreenStayUnread() {
        filter.appeared(stories[2])
        scroll(past: 3, seeing: 0)
        #expect(stories.map(read.contains) == [false, false, true, false])
    }

    @Test func listMovingByItselfMarksNothing() {
        stories.forEach(filter.appeared)
        filter.scrolledPast(stories[2], in: stories)
        #expect(!stories.contains(where: read.contains))
    }

    @Test func scrollingMarksNothingWhenTurnedOff() {
        settings.marksReadOnScroll = false
        scroll(past: 3)
        #expect(!stories.contains(where: read.contains))
    }

    @Test func scrollingKeepsWhatWasMarkedUnread() {
        scroll(past: 2)
        filter.toggleRead(stories[0])
        scroll(past: 3)
        #expect(stories.map(read.contains) == [false, true, true, false])
        filter.toggleRead(stories[0]) // by hand still works
        #expect(read.contains(stories[0]))
    }

    @Test func dismissedOfferUndoesNothing() {
        filter.toggleRead(stories[0])
        filter.dismissOffer()
        filter.undo()
        #expect(read.contains(stories[0]))
    }
}
