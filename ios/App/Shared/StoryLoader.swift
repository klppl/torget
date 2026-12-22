import Foundation
import Observation

/// Loads the stories for a request (a list's settings, or a search). A failed
/// reload of the same request keeps the stories already shown.
@MainActor @Observable
final class StoryLoader<Request: Equatable & Sendable> {
    typealias Load = @Sendable (Request) async throws -> [Story]

    private(set) var stories: [Story]?
    private(set) var errorMessage: String?

    private let load: Load
    private var current: Request?
    private var loaded: Request?
    private var loadedAt = Date.distantPast

    init(load: @escaping Load) {
        self.load = load
    }

    /// Loads unless the same request was answered less than five minutes ago.
    func loadIfNeeded(_ request: Request, now: Date = .now) async {
        if loaded == request, now.timeIntervalSince(loadedAt) < 5 * 60 { return }
        await reload(request, now: now)
    }

    func reload(_ request: Request, now: Date = .now) async {
        current = request
        if loaded != request { stories = nil }
        errorMessage = nil
        do {
            let result = try await load(request)
            guard request == current else { return }
            stories = result
            loaded = request
            loadedAt = now
        } catch is CancellationError {
            // The view went away or asked for something else.
        } catch {
            guard request == current else { return }
            errorMessage = error.localizedDescription
        }
    }

    func clear() {
        current = nil
        loaded = nil
        stories = nil
        errorMessage = nil
    }
}
