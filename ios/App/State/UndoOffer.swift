import Foundation

/// Something that was just marked as read, and what it takes to go back.
struct UndoOffer: Identifiable {
    let id = UUID()
    let message: String
    let change: ReadStories.Change
}
