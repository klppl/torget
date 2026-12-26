import Foundation
import Observation

/// Which read stories one list leaves out when they are hidden. Marking a
/// story as read removes it at once. Opening it or scrolling past it does not:
/// it stays, dimmed, until the list next refreshes, so nothing moves while you
/// read.
@MainActor @Observable
final class ReadFilter {
    /// Read stories are shown for now, until the list refreshes.
    private(set) var showsRead = false
    /// The latest change that can be undone.
    private(set) var offer: UndoOffer?

    /// Opened or scrolled past since the list was refreshed.
    private var kept: Set<Int64> = []
    /// The story whose article or page is open.
    @ObservationIgnored private var reading: Int64?
    /// Stories that have been on screen in this list.
    @ObservationIgnored private var seen: Set<Int64> = []
    /// Some were scrolled past since the list was refreshed.
    @ObservationIgnored private var passedAny = false
    /// A person is scrolling the list; it can also move when its contents change.
    @ObservationIgnored var isScrolling = false

    @ObservationIgnored private let read: ReadStories
    @ObservationIgnored private let settings: ReadingSettings

    init(read: ReadStories, settings: ReadingSettings) {
        self.read = read
        self.settings = settings
    }

    func visible(_ stories: [Story]) -> [Story] {
        guard settings.hidesRead, !showsRead else { return stories }
        return stories.filter { !read.contains($0) || kept.contains($0.id) }
    }

    // MARK: Reading

    func opened(_ story: Story) {
        reading = story.id
        if settings.hidesRead { kept.insert(story.id) }
    }

    func returnedToList() { reading = nil }

    /// The list has new contents. A story that is open right now stays until
    /// the next time. Returns whether stories you scrolled past left the list.
    @discardableResult
    func refreshed() -> Bool {
        let leaves = passedAny && settings.hidesRead
        kept = kept.filter { $0 == reading }
        showsRead = false
        passedAny = false
        return leaves
    }

    // MARK: Scrolling

    func appeared(_ story: Story) { seen.insert(story.id) }

    /// The story went off the top of the list. Marks it as read, and those above
    /// it, since a fast scroll can skip some. Not the ones that a refresh put
    /// there unseen, nor any you marked as unread.
    func scrolledPast(_ story: Story, in stories: [Story]) {
        guard settings.marksReadOnScroll, isScrolling, let index = stories.firstIndex(of: story) else { return }
        let passed = stories[...index].filter { seen.contains($0.id) && !read.contains($0) && !read.isKeptUnread($0) }
        guard !passed.isEmpty else { return }
        if settings.hidesRead { kept.formUnion(passed.map(\.id)) }
        read.insert(passed)
        passedAny = true
    }

    // MARK: Showing for now

    func showRead() { showsRead = true }

    func hideRead() {
        kept = []
        showsRead = false
    }

    // MARK: Marking

    func toggleRead(_ story: Story) {
        kept.remove(story.id)
        guard !read.contains(story) else {
            read.remove(story)
            return
        }
        let change = read.insert([story])
        // Without hiding, the story is still there to swipe again.
        if visible([story]).isEmpty { offer = UndoOffer(message: "Marked as read", change: change) }
    }

    // MARK: Undo

    func undo() {
        guard let offer else { return }
        read.undo(offer.change)
        self.offer = nil
    }

    func dismissOffer() { offer = nil }
}
