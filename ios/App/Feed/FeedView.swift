import SwiftUI

struct FeedView: View {
    let feed: Feed
    let api: APIClient

    @State private var model: FeedModel
    @State private var path: [Story] = []
    @State private var page: WebPage?
    @Environment(\.scenePhase) private var scenePhase

    init(feed: Feed, api: APIClient) {
        self.feed = feed
        self.api = api
        _model = State(initialValue: FeedModel(window: feed.defaultWindow) { window in
            try await api.stories(feed, window: window)
        })
    }

    var body: some View {
        NavigationStack(path: $path) {
            List {
                if let stories = model.stories {
                    if let message = model.errorMessage {
                        Label(message, systemImage: "exclamationmark.triangle")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    ForEach(stories) { story in
                        StoryRow(story: story, open: open) { path.append(story) }
                    }
                }
            }
            .listStyle(.plain)
            .overlay { placeholder }
            .refreshable { await model.reload() }
            .navigationTitle(feed.title)
            .toolbar { windowMenu }
            .navigationDestination(for: Story.self) { story in
                StoryDetailView(story: story, api: api, open: open)
            }
        }
        .task(id: model.window) { await model.loadIfNeeded() }
        .onChange(of: scenePhase) {
            if scenePhase == .active { Task { await model.loadIfNeeded() } }
        }
        .fullScreenCover(item: $page) { page in
            SafariView(url: page.url).ignoresSafeArea()
        }
    }

    @ViewBuilder private var placeholder: some View {
        if let stories = model.stories {
            if stories.isEmpty {
                ContentUnavailableView("No stories", systemImage: feed.symbol,
                                       description: Text("Nothing was posted in this period. Try a longer one."))
            }
        } else if let message = model.errorMessage {
            ContentUnavailableView {
                Label("Couldn’t load stories", systemImage: "wifi.exclamationmark")
            } description: {
                Text(message)
            } actions: {
                Button("Try again") { Task { await model.reload() } }
                    .buttonStyle(.borderedProminent)
            }
        } else {
            ProgressView()
        }
    }

    private var windowMenu: some View {
        Menu {
            Picker("Time period", selection: $model.window) {
                ForEach(TimeWindow.allCases) { Text($0.title).tag($0) }
            }
        } label: {
            Text(model.window.rawValue)
        }
        .accessibilityLabel("Time period")
        .accessibilityValue(model.window.title)
    }

    private func open(_ url: URL) { page = WebPage(url: url) }
}
