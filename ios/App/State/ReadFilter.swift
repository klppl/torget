import Foundation
import Observation

/// Which read stories one list leaves out when they are hidden. Marking a
/// story as read removes it at once. Opening one does not: it stays, dimmed,
/// until the list next refreshes, so it never goes away while you read it.
@MainActor @Observable
final class ReadFilter {
    /// Read stories are shown for now, until the list refreshes.
    private(set) var showsRead = false
    /// The latest change that can be undone.
    private(set) var offer: UndoOffer?

    /// Opened since the list was refreshed.
    private var kept: Set<Int64> = []
    /// The story whose article or page is open.
    @ObservationIgnored private var reading: Int64?

    @ObservationIgnored private let read: ReadStories
    @ObservationIgnored private let visit: Visit
    @ObservationIgnored private let settings: ReadingSettings

    init(read: ReadStories, visit: Visit, settings: ReadingSettings) {
        self.read = read
        self.visit = visit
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
    /// the next time.
    func refreshed() {
        kept = kept.filter { $0 == reading }
        showsRead = false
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

    func markAllRead(_ stories: [Story]) {
        offer = UndoOffer(message: "All marked as read", change: read.insert(stories), previousMark: visit.mark, kept: kept)
        visit.markAllRead()
        kept = []
    }

    // MARK: Undo

    func undo() {
        guard let offer else { return }
        read.undo(offer.change)
        if let mark = offer.previousMark { visit.undoMarkAllRead(to: mark) }
        kept.formUnion(offer.kept)
        self.offer = nil
    }

    func dismissOffer() { offer = nil }
}
