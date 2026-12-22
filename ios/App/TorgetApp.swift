import SwiftUI

@main
struct TorgetApp: App {
    @State private var sources = SourceCatalog()
    @State private var hidden = HiddenSources()
    @State private var visit = Visit()
    @State private var read = ReadStories()
    @Environment(\.scenePhase) private var scenePhase
    private let api = APIClient.live

    var body: some Scene {
        WindowGroup {
            TabView {
                ForEach(Feed.allCases) { feed in
                    Tab(feed.title, systemImage: feed.symbol) {
                        FeedView(feed: feed, api: api)
                    }
                }
                Tab(role: .search) {
                    SearchView(api: api)
                }
            }
            .environment(sources)
            .environment(hidden)
            .environment(visit)
            .environment(read)
            .onChange(of: scenePhase, initial: true) {
                switch scenePhase {
                case .active: visit.resume()
                case .background: visit.pause()
                default: break
                }
            }
        }
    }
}
