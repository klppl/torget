import SwiftUI

@main
struct TorgetApp: App {
    @State private var sources = SourceCatalog()
    private let api = APIClient.live

    var body: some Scene {
        WindowGroup {
            TabView {
                ForEach(Feed.allCases) { feed in
                    Tab(feed.title, systemImage: feed.symbol) {
                        FeedView(feed: feed, api: api)
                    }
                }
            }
            .environment(sources)
            .task { await sources.load(from: api) }
        }
    }
}
