import Foundation
import Observation

/// The stories you have opened, remembered between launches.
@MainActor @Observable
final class ReadStories {
    /// More than the server keeps of what one person reads; the oldest go first.
    static let limit = 2000
    private static let key = "readStories"

    private var ids: Set<Int64>
    @ObservationIgnored private var ordered: [Int64]
    @ObservationIgnored private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        let saved = defaults.array(forKey: Self.key) as? [Int64] ?? []
        ordered = saved
        ids = Set(saved)
    }

    func contains(_ story: Story) -> Bool { ids.contains(story.id) }

    func insert(_ story: Story) {
        guard ids.insert(story.id).inserted else { return }
        ordered.append(story.id)
        if ordered.count > Self.limit {
            ids.remove(ordered.removeFirst())
        }
        defaults.set(ordered, forKey: Self.key)
    }

    func remove(_ story: Story) {
        guard ids.remove(story.id) != nil else { return }
        ordered.removeAll { $0 == story.id }
        defaults.set(ordered, forKey: Self.key)
    }
}
