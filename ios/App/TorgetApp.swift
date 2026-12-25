import SwiftUI

@main
struct TorgetApp: App {
    @State private var sources = SourceCatalog()
    @State private var hidden = HiddenSources()
    @State private var visit = Visit()
    @State private var read = ReadStories()
    @State private var settings = ReadingSettings()
    @Environment(\.scenePhase) private var scenePhase
    private let api = APIClient.live

    var body: some Scene {
        WindowGroup {
            TabView {
                ForEach(Feed.allCases) { feed in
                    Tab(feed.title, systemImage: feed.symbol) {
                        FeedView(feed: feed, api: api, filter: ReadFilter(read: read, visit: visit, settings: settings))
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
            .environment(settings)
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
