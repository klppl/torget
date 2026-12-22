import SwiftUI

/// What a story row can do.
struct StoryActions {
    /// Opens the article or one of the discussions.
    let open: (Story, URL) -> Void
    let showDetails: (Story) -> Void
}

/// A navigation stack whose content can open articles and story pages.
struct StoryStack<Content: View>: View {
    let api: APIClient
    @ViewBuilder let content: (StoryActions) -> Content

    @State private var path: [Story] = []
    @State private var page: WebPage?
    @Environment(ReadStories.self) private var read

    var body: some View {
        NavigationStack(path: $path) {
            content(StoryActions(open: open) { path.append($0) })
                .navigationDestination(for: Story.self) { story in
                    StoryDetailView(story: story, api: api) { open(story, $0) }
                }
        }
        .fullScreenCover(item: $page) { page in
            SafariView(url: page.url).ignoresSafeArea()
        }
    }

    /// Opening the article marks the story as read; a discussion does not,
    /// unless it is all there is.
    private func open(_ story: Story, _ url: URL) {
        if url == story.link { read.insert(story) }
        page = WebPage(url: url)
    }
}
