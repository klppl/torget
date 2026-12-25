import SwiftUI

/// What a story row can do.
struct StoryActions {
    /// Opens the article or one of the discussions.
    let open: (Story, URL) -> Void
    let showDetails: (Story) -> Void
    /// Marks the story as read, or unread if it is read.
    let toggleRead: (Story) -> Void
}

/// A navigation stack whose content can open articles and story pages. Give
/// it the list's filter if read stories can be hidden there.
struct StoryStack<Content: View>: View {
    let api: APIClient
    var filter: ReadFilter?
    @ViewBuilder let content: (StoryActions) -> Content

    @State private var path: [Story] = []
    @State private var page: WebPage?
    @Environment(ReadStories.self) private var read
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        NavigationStack(path: $path) {
            content(StoryActions(open: open, showDetails: showDetails, toggleRead: toggleRead))
                .navigationDestination(for: Story.self) { story in
                    StoryDetailView(story: story, api: api) { open(story, $0) }
                }
        }
        .fullScreenCover(item: $page) { page in
            SafariView(url: page.url).ignoresSafeArea()
        }
        .onChange(of: path.isEmpty && page == nil) { _, isListShown in
            if isListShown { filter?.returnedToList() }
        }
    }

    /// Opening the article marks the story as read; a discussion does not,
    /// unless it is all there is.
    private func open(_ story: Story, _ url: URL) {
        filter?.opened(story)
        if url == story.link { read.insert(story) }
        page = WebPage(url: url)
    }

    private func showDetails(_ story: Story) {
        filter?.opened(story)
        path.append(story)
    }

    private func toggleRead(_ story: Story) {
        withAnimation(reduceMotion ? nil : .default) {
            if let filter { filter.toggleRead(story) } else { read.toggle(story) }
        }
    }
}
