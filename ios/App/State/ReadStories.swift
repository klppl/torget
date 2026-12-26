import Foundation
import Observation

/// The stories you have opened, scrolled past or marked as read, remembered between launches.
@MainActor @Observable
final class ReadStories {
    /// More than the server keeps of what one person reads; the oldest go first.
    static let limit = 5000
    private static let key = "readStories"

    private var ids: Set<Int64>
    @ObservationIgnored private var ordered: [Int64]
    /// Marked as unread by hand, until the app is restarted.
    @ObservationIgnored private var keptUnread: Set<Int64> = []
    @ObservationIgnored private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        let saved = defaults.array(forKey: Self.key) as? [Int64] ?? []
        ordered = saved
        ids = Set(saved)
    }

    func contains(_ story: Story) -> Bool { ids.contains(story.id) }

    /// Marked as unread by hand, so scrolling past it should not undo that.
    func isKeptUnread(_ story: Story) -> Bool { keptUnread.contains(story.id) }

    /// What marking stories as read changed, so it can be undone.
    struct Change {
        fileprivate let added: [Int64]
        /// The oldest ones, pushed out by the limit.
        fileprivate let dropped: [Int64]
    }

    func insert(_ story: Story) { insert([story]) }

    /// Marks them all, saving once.
    @discardableResult
    func insert(_ stories: [Story]) -> Change {
        let added = stories.map(\.id).filter { ids.insert($0).inserted }
        keptUnread.subtract(added)
        let all = ordered + added
        let dropped = Array(all.prefix(max(0, all.count - Self.limit)))
        if !added.isEmpty { replace(with: Array(all.dropFirst(dropped.count))) }
        return Change(added: added, dropped: dropped)
    }

    func remove(_ story: Story) {
        guard ids.contains(story.id) else { return }
        keptUnread.insert(story.id)
        replace(with: ordered.filter { $0 != story.id })
    }

    func toggle(_ story: Story) {
        if contains(story) { remove(story) } else { insert(story) }
    }

    /// Takes back one change; stories read since then stay read.
    func undo(_ change: Change) {
        let added = Set(change.added)
        let kept = ordered.filter { !added.contains($0) }
        let dropped = change.dropped.filter { !added.contains($0) && !ids.contains($0) }
        replace(with: Array((dropped + kept).suffix(Self.limit)))
    }

    private func replace(with new: [Int64]) {
        ordered = new
        ids = Set(new)
        defaults.set(new, forKey: Self.key)
    }
}
