import SwiftUI

struct FeedView: View {
    let feed: Feed
    let api: APIClient

    @State private var loader: StoryLoader<FeedRequest>
    @State private var filter: ReadFilter
    @State private var window: TimeWindow
    @State private var showsSettings = false
    @Environment(HiddenSources.self) private var hidden
    @Environment(SourceCatalog.self) private var sources
    @Environment(Visit.self) private var visit
    @Environment(ReadStories.self) private var read
    @Environment(ReadingSettings.self) private var settings
    @Environment(\.scenePhase) private var scenePhase

    init(feed: Feed, api: APIClient, filter: ReadFilter) {
        self.feed = feed
        self.api = api
        _filter = State(initialValue: filter)
        _window = State(initialValue: feed.defaultWindow)
        let cache = DiskCache.shared
        _loader = State(initialValue: StoryLoader { request in
            let stories = try await api.stories(feed, request)
            await cache.save(stories, for: feed, request)
            return stories
        } restore: { request in
            await cache.stories(for: feed, request).map { ($0.stories, $0.savedAt) }
        })
    }

    private static let newRow = "new"

    private var request: FeedRequest { FeedRequest(window: window, hidden: hidden.names) }

    var body: some View {
        StoryStack(api: api, filter: filter) { actions in
            ScrollViewReader { scroller in
                List {
                    if let stories = loader.stories {
                        if let message = loader.errorMessage {
                            LoadProblemRow(message: message, loadedAt: loader.loadedAt)
                        }
                        let visible = filter.visible(stories)
                        // Read ones count too: were the row to go away while you scroll, the list would jump.
                        NewStoriesRow(count: visible.count(where: visit.isNew)).id(Self.newRow)
                        ForEach(visible) { story in
                            StoryRow(story: story, actions: actions)
                                .onAppear { filter.appeared(story) }
                                .onGeometryChange(for: Bool.self) { $0.isAboveScrollView } action: { isAbove in
                                    if isAbove { filter.scrolledPast(story, in: stories) }
                                }
                        }
                    }
                }
                .onChange(of: loader.loadedAt) {
                    if filter.refreshed() { scrollToTop(scroller) }
                }
            }
            .listStyle(.plain)
            .onScrollPhaseChange { _, phase in filter.isScrolling = phase.isByHand }
            .overlay { placeholder }
            .safeAreaInset(edge: .bottom) { UndoBar(filter: filter) }
            .onDisappear { filter.dismissOffer() }
            .refreshable {
                await sources.loadIfNeeded(from: api)
                await loader.reload(request)
            }
            .navigationTitle(feed.title)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("Settings", systemImage: "gearshape") { showsSettings = true }
                }
                ToolbarItemGroup {
                    SourcesMenu()
                    windowMenu
                }
            }
        }
        .sheet(isPresented: $showsSettings) { SettingsView() }
        .onChange(of: settings.hidesRead) { filter.hideRead() }
        .task { await sources.loadIfNeeded(from: api) }
        .task(id: request) { await loader.loadIfNeeded(request) }
        .onChange(of: scenePhase) {
            if scenePhase == .active { Task { await loader.loadIfNeeded(request) } }
        }
    }

    /// The stories above were scrolled past and are gone now, so this is where
    /// you were. Left alone, the list would skip as many unread ones.
    private func scrollToTop(_ scroller: ScrollViewProxy) {
        let visible = filter.visible(loader.stories ?? [])
        guard let first = visible.first else { return }
        if visit.mark != nil, visible.contains(where: visit.isNew) {
            scroller.scrollTo(Self.newRow, anchor: .top)
        } else {
            scroller.scrollTo(first.id, anchor: .top)
        }
    }

    @ViewBuilder private var placeholder: some View {
        if let stories = loader.stories {
            if stories.isEmpty {
                if hidden.hidesAll(of: sources) {
                    AllSitesHidden()
                } else {
                    ContentUnavailableView("No stories", systemImage: feed.symbol,
                                           description: Text("Nothing was posted in this period. Try a longer one."))
                }
            } else if filter.visible(stories).isEmpty {
                AllStoriesRead(count: stories.count, filter: filter)
            }
        } else if let message = loader.errorMessage {
            LoadFailed(message: message) {
                await sources.loadIfNeeded(from: api)
                await loader.reload(request)
            }
        } else {
            ProgressView()
        }
    }

    private var windowMenu: some View {
        Menu {
            Picker("Time period", selection: $window) {
                ForEach(TimeWindow.allCases) { Text($0.title).tag($0) }
            }
        } label: {
            Text(window.rawValue)
        }
        .accessibilityLabel("Time period")
        .accessibilityValue(window.title)
    }
}

private extension GeometryProxy {
    /// Off the top of the list, behind the navigation bar.
    var isAboveScrollView: Bool { frame(in: .scrollView).maxY < 0 }
}

private extension ScrollPhase {
    /// Moved by a finger, or still rolling from one; not by the app.
    var isByHand: Bool { self == .tracking || self == .interacting || self == .decelerating }
}
