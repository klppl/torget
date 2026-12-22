# Torget for iOS

A SwiftUI client for Torget's [JSON API](../README.md#json-api): the Hot, Rising,
New and Top lists, search, and a story page with every discussion and its
history. Hidden sites, read stories, the last visit and the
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

Tests:

```sh
xcodebuild -project Torget.xcodeproj -scheme Torget \
  -destination 'platform=iOS Simulator,name=iPhone 17' test
```

A new site shows up without an app update, with a grey badge. To give it its
colour, add `src-<name>` to the asset catalog and to `knownSources` in
`App/Shared/SourceBadge.swift`.
