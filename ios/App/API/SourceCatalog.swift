import Observation

/// The sites and their display names. Falls back to the raw name until loaded.
@MainActor @Observable
final class SourceCatalog {
    private(set) var all: [Source] = []
    @ObservationIgnored private var isCurrent = false

    func label(_ name: String) -> String { find(name)?.label ?? name }
    func short(_ name: String) -> String { find(name)?.short ?? name }

    /// Fetches the sites once per launch, with the saved ones until then. A
    /// failure is not shown: the lists report the same problem themselves.
    func loadIfNeeded(from api: APIClient, cache: DiskCache = .shared) async {
        if all.isEmpty, let saved = await cache.load([Source].self, named: "sources") { all = saved }
        guard !isCurrent, let sources = try? await api.sources() else { return }
        all = sources
        isCurrent = true
        await cache.save(sources, as: "sources")
    }

    private func find(_ name: String) -> Source? { all.first { $0.name == name } }
}
