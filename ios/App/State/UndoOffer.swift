import Foundation

/// Something that was just marked as read, and what it takes to go back.
struct UndoOffer: Identifiable {
    let id = UUID()
    let message: String
    let change: ReadStories.Change
    /// The visit's mark before "Mark all read"; nil when it was not touched.
    var previousMark: Date?
    /// The opened stories that were still in the list.
    var kept: Set<Int64> = []
}
