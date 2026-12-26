# Torget for iOS

A SwiftUI client for Torget's [JSON API](../README.md#json-api): the Hot, Rising,
New and Top lists, search, and a story page with every discussion and its
history. Hidden sites, read stories, settings, the last visit and the
last copy of each list (shown when the server can't be reached) are stored on
the device.
iOS 26 or later, no third-party packages.

```sh
cd ios
xcodegen generate     # Torget.xcodeproj is generated, not committed
open Torget.xcodeproj
```

Debug builds read `http://localhost:8080`, so run `./torget` on the same Mac, or
set `TORGET_API_URL` in the scheme's environment. Release builds read
`https://torget.geek.nu`. Both are set in `project.yml`.

## Read stories

Opening an article marks its story as read. So does swiping a row to the right,
or its long-press menu; both also mark it as unread.

Scrolling a story off the top of Hot, Rising, New or Top marks it as read too.
"Mark as read on scroll" in Settings turns that off. The last stories in a list
never leave the top, so they stay unread. A story you marked as unread by hand
is left alone until the app restarts.

"Hide read stories" in Settings (off at first) leaves read stories out of Hot,
Rising, New and Top. Search always shows them. The app does the filtering, in
`App/State/ReadFilter.swift`:

- A story you mark as read leaves the list at once, with a few seconds to undo.
- A story you open or scroll past stays, dimmed, until the list next refreshes: when you pull
  down, change the period or sites, or come back to a list older than five
  minutes. If it is still open then, it stays until the refresh after that.
- When everything in a list is read, "Show read stories" brings them back until
  the same refresh.

## Tests

```sh
xcodebuild -project Torget.xcodeproj -scheme Torget \
  -destination 'platform=iOS Simulator,name=iPhone 17' test
```

A new site shows up without an app update, with a grey badge. To give it its
colour, add `src-<name>` to the asset catalog and to `knownSources` in
`App/Shared/SourceBadge.swift`.
