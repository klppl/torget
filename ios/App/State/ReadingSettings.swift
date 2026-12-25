import Foundation
import Observation

/// Choices made on the settings screen, remembered between launches.
@MainActor @Observable
final class ReadingSettings {
    private static let key = "hideReadStories"

    /// Leaves read stories out of the ranked lists. Search always shows them.
    var hidesRead: Bool {
        didSet { defaults.set(hidesRead, forKey: Self.key) }
    }

    @ObservationIgnored private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        hidesRead = defaults.bool(forKey: Self.key)
    }
}
