import Foundation
import Observation

/// The state of one list. A failed reload keeps the stories already shown.
@MainActor @Observable
final class FeedModel {
    typealias Load = @Sendable (TimeWindow) async throws -> [Story]

    /// How old a list may get before returning to it reloads.
    static let maxAge: TimeInterval = 5 * 60

    var window: TimeWindow
    private(set) var stories: [Story]?
    private(set) var errorMessage: String?

    private let load: Load
    private var loadedWindow: TimeWindow?
    private var loadedAt = Date.distantPast

    init(window: TimeWindow, load: @escaping Load) {
        self.window = window
        self.load = load
    }

    func loadIfNeeded(now: Date = .now) async {
        if loadedWindow == window, now.timeIntervalSince(loadedAt) < Self.maxAge { return }
        await reload(now: now)
    }

    func reload(now: Date = .now) async {
        let requested = window
        if loadedWindow != requested { stories = nil }
        errorMessage = nil
        do {
            let result = try await load(requested)
            guard requested == window else { return }
            stories = result
            loadedWindow = requested
            loadedAt = now
        } catch is CancellationError {
            // The view went away or asked for something else.
        } catch {
            guard requested == window else { return }
            errorMessage = error.localizedDescription
        }
    }
}
