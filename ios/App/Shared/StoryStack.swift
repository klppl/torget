import SwiftUI

/// What a story row can do.
struct StoryActions {
    let open: (URL) -> Void
    let showDetails: (Story) -> Void
}

/// A navigation stack whose content can open articles and story pages.
struct StoryStack<Content: View>: View {
    let api: APIClient
    @ViewBuilder let content: (StoryActions) -> Content

    @State private var path: [Story] = []
    @State private var page: WebPage?

    var body: some View {
        NavigationStack(path: $path) {
            content(StoryActions(open: open) { path.append($0) })
                .navigationDestination(for: Story.self) { story in
                    StoryDetailView(story: story, api: api, open: open)
                }
        }
        .fullScreenCover(item: $page) { page in
            SafariView(url: page.url).ignoresSafeArea()
        }
    }

    private func open(_ url: URL) { page = WebPage(url: url) }
}
