import Observation

/// The sites and their display names. Falls back to the raw name until loaded.
@MainActor @Observable
final class SourceCatalog {
    private(set) var all: [Source] = []

    func label(_ name: String) -> String { find(name)?.label ?? name }
    func short(_ name: String) -> String { find(name)?.short ?? name }

    /// A failure is not shown: the lists report the same problem themselves.
    func loadIfNeeded(from api: APIClient) async {
        guard all.isEmpty, let sources = try? await api.sources() else { return }
        all = sources
    }

    private func find(_ name: String) -> Source? { all.first { $0.name == name } }
}
