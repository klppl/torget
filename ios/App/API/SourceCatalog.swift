import Observation

/// Display names of the sites. Falls back to the raw name until loaded.
@MainActor @Observable
final class SourceCatalog {
    private var byName: [String: Source]

    init(_ sources: [Source] = []) {
        byName = Self.index(sources)
    }

    func label(_ name: String) -> String { byName[name]?.label ?? name }
    func short(_ name: String) -> String { byName[name]?.short ?? name }

    /// A failure is not shown: the lists report the same problem themselves.
    func load(from api: APIClient) async {
        guard let sources = try? await api.sources() else { return }
        byName = Self.index(sources)
    }

    private static func index(_ sources: [Source]) -> [String: Source] {
        Dictionary(sources.map { ($0.name, $0) }, uniquingKeysWith: { first, _ in first })
    }
}
