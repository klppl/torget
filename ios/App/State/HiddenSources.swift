import Foundation
import Observation

/// The sites left out of lists and search, remembered between launches.
@MainActor @Observable
final class HiddenSources {
    private static let key = "hiddenSources"

    var names: Set<String> {
        didSet { defaults.set(names.sorted(), forKey: Self.key) }
    }

    @ObservationIgnored private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        names = Set(defaults.stringArray(forKey: Self.key) ?? [])
    }

    func hidesAll(of sources: SourceCatalog) -> Bool {
        !sources.all.isEmpty && sources.all.allSatisfy { names.contains($0.name) }
    }

    /// Bindable per site: `$hidden[shows: name]`.
    subscript(shows name: String) -> Bool {
        get { !names.contains(name) }
        set { if newValue { names.remove(name) } else { names.insert(name) } }
    }
}
