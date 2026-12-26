import Foundation
import Observation

/// Choices made on the settings screen, remembered between launches.
@MainActor @Observable
final class ReadingSettings {
    private static let hidesReadKey = "hideReadStories"
    private static let marksReadOnScrollKey = "markReadOnScroll"

    /// Leaves read stories out of the ranked lists. Search always shows them.
    var hidesRead: Bool {
        didSet { defaults.set(hidesRead, forKey: Self.hidesReadKey) }
    }

    /// Marks stories as read when they are scrolled off the top of a list.
    var marksReadOnScroll: Bool {
        didSet { defaults.set(marksReadOnScroll, forKey: Self.marksReadOnScrollKey) }
    }

    @ObservationIgnored private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        hidesRead = defaults.bool(forKey: Self.hidesReadKey)
        marksReadOnScroll = defaults.object(forKey: Self.marksReadOnScrollKey) as? Bool ?? true
    }
}
