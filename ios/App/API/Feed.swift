/// The ranked lists, named as in the API's `view` parameter.
enum Feed: String, CaseIterable, Identifiable, Sendable {
    case hot, rising, new, top

    var id: Self { self }

    var title: String {
        switch self {
        case .hot: "Hot"
        case .rising: "Rising"
        case .new: "New"
        case .top: "Top"
        }
    }

    var symbol: String {
        switch self {
        case .hot: "flame"
        case .rising: "chart.line.uptrend.xyaxis"
        case .new: "clock"
        case .top: "trophy"
        }
    }

    var defaultWindow: TimeWindow { self == .top ? .day : .twoDays }
}

/// What a list shows. `hidden` are source names.
struct FeedRequest: Codable, Equatable, Sendable {
    var window: TimeWindow
    var hidden: Set<String> = []
}

struct SearchRequest: Equatable, Sendable {
    var text: String
    var hidden: Set<String> = []
}

/// How far back a list looks, named as in the API's `t` parameter.
enum TimeWindow: String, Codable, CaseIterable, Identifiable, Sendable {
    case day = "24h"
    case twoDays = "48h"
    case week = "7d"

    var id: Self { self }

    var title: String {
        switch self {
        case .day: "Last 24 hours"
        case .twoDays: "Last 48 hours"
        case .week: "Last 7 days"
        }
    }
}
