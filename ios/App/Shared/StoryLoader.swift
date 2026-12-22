import Foundation
import Observation

/// Loads the stories for a request (a list's settings, or a search). When that
/// fails, the stories already shown for it stay, or a saved copy is used.
@MainActor @Observable
final class StoryLoader<Request: Equatable & Sendable> {
    typealias Load = @Sendable (Request) async throws -> [Story]
    typealias Restore = @Sendable (Request) async -> (stories: [Story], savedAt: Date)?

    private(set) var stories: [Story]?
    private(set) var errorMessage: String?
    /// When the shown stories were loaded.
    private(set) var loadedAt: Date?

    private let load: Load
    private let restore: Restore
    private var current: Request?
    private var shown: Request?
    private var isSavedCopy = false

    init(load: @escaping Load, restore: @escaping Restore = { _ in nil }) {
        self.load = load
        self.restore = restore
    }

    /// Loads unless the same request was answered less than five minutes ago.
    func loadIfNeeded(_ request: Request, now: Date = .now) async {
        if shown == request, !isSavedCopy, let loadedAt, now.timeIntervalSince(loadedAt) < 5 * 60 { return }
        await reload(request, now: now)
    }

    func reload(_ request: Request, now: Date = .now) async {
        current = request
        if shown != request { stories = nil }
        errorMessage = nil
        do {
            let result = try await load(request)
            guard request == current else { return }
            show(result, for: request, from: now, saved: false)
        } catch is CancellationError {
            // The view went away or asked for something else.
        } catch {
            if stories == nil, let copy = await restore(request), request == current {
                show(copy.stories, for: request, from: copy.savedAt, saved: true)
            }
            guard request == current else { return }
            errorMessage = error.localizedDescription
        }
    }

    func clear() {
        current = nil
        shown = nil
        stories = nil
        errorMessage = nil
        loadedAt = nil
    }

    private func show(_ stories: [Story], for request: Request, from date: Date, saved: Bool) {
        self.stories = stories
        shown = request
        loadedAt = date
        isSavedCopy = saved
    }
}
