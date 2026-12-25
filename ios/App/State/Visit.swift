import Foundation
import Observation

/// New since your last visit, as on the website. Coming back after more than
/// half an hour starts a new visit: stories first seen after the previous one
/// ended are new.
@MainActor @Observable
final class Visit {
    static let gap: TimeInterval = 30 * 60

    /// When the previous visit ended; nil during the first one.
    private(set) var mark: Date?

    @ObservationIgnored private var last: Date?
    @ObservationIgnored private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        mark = Self.date(defaults, "visit.mark")
        last = Self.date(defaults, "visit.last")
    }

    /// The app came to the front.
    func resume(now: Date = .now) {
        if let last, now.timeIntervalSince(last) > Self.gap { mark = last }
        last = now
        save()
    }

    /// The app is being left.
    func pause(now: Date = .now) {
        last = now
        save()
    }

    func markAllRead(now: Date = .now) {
        mark = now
        last = now
        save()
    }

    /// Brings back the New labels that `markAllRead` cleared.
    func undoMarkAllRead(to previous: Date) {
        mark = previous
        save()
    }

    func isNew(_ story: Story) -> Bool {
        guard let mark, let firstSeen = story.firstSeen else { return false }
        return firstSeen > mark
    }

    private func save() {
        defaults.set(mark?.timeIntervalSince1970, forKey: "visit.mark")
        defaults.set(last?.timeIntervalSince1970, forKey: "visit.last")
    }

    private static func date(_ defaults: UserDefaults, _ key: String) -> Date? {
        let seconds = defaults.double(forKey: key)
        return seconds > 0 ? Date(timeIntervalSince1970: seconds) : nil
    }
}
