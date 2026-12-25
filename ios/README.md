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

"Hide read stories" in Settings (off at first) leaves read stories out of Hot,
Rising, New and Top. Search always shows them. The app does the filtering, in
`App/State/ReadFilter.swift`:

- A story you mark as read leaves the list at once, with a few seconds to undo.
- A story you open stays, dimmed, until the list next refreshes: when you pull
  down, change the period or sites, or come back to a list older than five
  minutes. If it is still open then, it stays until the refresh after that.
- "Show" brings the hidden ones back until the same refresh.

"Mark all read" marks every story in that list as read and clears the New
labels in all lists. Undo restores both.

## Tests

```sh
xcodebuild -project Torget.xcodeproj -scheme Torget \
  -destination 'platform=iOS Simulator,name=iPhone 17' test
```

A new site shows up without an app update, with a grey badge. To give it its
colour, add `src-<name>` to the asset catalog and to `knownSources` in
`App/Shared/SourceBadge.swift`.
