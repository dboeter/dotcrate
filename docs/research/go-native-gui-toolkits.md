# Go-native GUI toolkits for dotcrate-ui

> **Status:** Research note, 2026-11-17. Not a plan and not authority.
> [gui.md](../architecture/gui.md) and the ADRs remain authority
> for the GUI. Follows [gpui-for-dotcrate-ui.md](gpui-for-dotcrate-ui.md), which
> named Go-native toolkits as the option to research next.
>
> G1–G8 and "the roadmap" name the decisions of the GUI design and the
> agent config manager roadmap, two plans removed from `docs/plans/` once
> built.
>
> **Subject:** Gio (`gioui.org` v0.10.3) and Fyne (`fyne.io/fyne/v2`
> v2.8.2), the two Go toolkits that draw their own widgets. Wails is
> mentioned briefly.
>
> **Verification:** Hello-world probes of Gio and Fyne were built and
> run on the design machine (WSL2 with WSLg, Go 1.27, gcc 15), in a
> scratch module outside this repo. Widget lists and accessibility come
> from reading each module's source in the Go module cache. Release
> dates come from each project's site. Nobody looked at a probe window;
> the evidence is program output. macOS was not tested. Wails was not
> probed.

## Conclusion

Keep the Svelte plan. A Go-native toolkit removes the localhost HTTP
server and its security layer, which is a real gain. But it moves a
cost from the developer to every user: both toolkits need cgo and C
headers for the window system to build on Linux, so `go install` fails
on a machine without them. The same headers are needed to run
`go test ./...` and `golangci-lint run` in this repo, unless `dotcrate-ui`
is kept out of the root module's build. The Svelte plan needs no system
libraries anywhere, and only the frontend developer needs Node.

If a native window becomes a goal later, Fyne fits the screens better
(it ships a table, a tree and a text grid), and Gio fits the install
path better (smaller, fewer dependencies, no cgo on Windows).

## Why a Go toolkit is different from GPUI

A Go toolkit can live in `cmd/dotcrate-ui` in this module and import
`internal/app` directly. No second language, no bridge, and no second
process. That is what makes it worth a look after GPUI.

## The same three tests as GPUI

- **Scope.** gui.md lists "a desktop wrapper" as out of scope.
  A Gio or Fyne window is a desktop application, so this line changes
  too.
- **ADR 0013.** It is superseded either way: with no web frontend,
  there is no `dist/` to commit. A new ADR would replace it.
- **Install path.** `go install` still runs, but not on every machine.
  See the probes below. This is the deciding cost.

## What the probes showed

| | Gio v0.10.3 | Fyne v2.8.2 |
| --- | --- | --- |
| Default Linux build | Failed: `xkbcommon-x11` and `x11-xcb` headers missing | Failed: `libXxf86vm` missing at link time |
| Wayland-only Linux build | Built with `-tags nox11` | Built with `-tags wayland` |
| Ran under WSLg | First frame after about 0.5 s (two runs). The very first run drew nothing in 4 s; not explained, possibly a cold start. | Started after 0.33 s. A canvas capture after 3 s held one flat colour, so drawing is not confirmed. |
| Windows build without cgo | Built (`GOOS=windows CGO_ENABLED=0`) | Failed: its OpenGL binding needs cgo |
| Windows run | Not tested: launching the `.exe` from WSL failed in WSL's process bridge before the program started | Not built |
| Binary size (hello world) | 10 MB | 33 MB |
| Lines in `require` blocks | 8 | 34 |

Both toolkits print `libEGL` warnings under WSLg. They may mean
software rendering. Not checked.

`go vet` of the Gio probe without the headers fails the same way the
build does, and with `CGO_ENABLED=0` it fails on Linux because Gio's
Vulkan package needs cgo. So a toolkit in the root module makes
`go test ./...` and `golangci-lint run` need the headers in CI and on
every contributor's machine.

Two ways to keep the root checks free of it, neither tested:

- **A build tag** on every file in `cmd/dotcrate-ui` (for example
  `//go:build gui`). `go test ./...` skips it, and users run
  `go install -tags gui …/cmd/dotcrate-ui@latest`. CI needs a separate job
  with the headers to build it at all.
- **A nested module** at `cmd/dotcrate-ui`. The roadmap (Phase 6) records
  that a nested module can import `internal/app`. Its `go.mod` must not
  hold a `replace` line, because `go install pkg@version` refuses a
  module with one (documented Go behaviour, not tried here). So it
  depends on a tagged version of the root module, and local development
  uses a `go.work` file.

## What would go away from gui.md

- **G4 (local security)** goes completely: no port, no launch token,
  no cookie and key, no `Host` or `Origin` checks.
- **G7 (API types and golden test)** goes: views go straight from the
  facade to widgets.
- **The HTTP parts of G3** go: revisions on responses, `409 busy` and
  `stale`, the event stream with `Last-Event-ID`, `GET /jobs/current`,
  and the client wrapper in G1.
- **Node, Vite, Vitest, svelte-check and the `dist/` freshness check**
  go, and so does the frontend CI job.

## What would stay

- **The core of G3.** A `Session` is still not safe for concurrent use.
  Long calls (`RunContext`, `Add`, `Browse`, `BrowseSource`, `Vet`)
  must still run off the UI thread, one at a time, with cancel. Each
  toolkit has its own rule for updating widgets from another goroutine
  (Fyne 2.8: `fyne.Do`; Gio: invalidate the window and redraw).
- **G5 (escaping).** Invalid UTF-8, bidirectional overrides, lone CRs
  and runs of whitespace must still be escaped, so the reviewer sees
  exactly what they approve. There is no HTML sink, so the markup risk
  goes away. The rest does not.
- **G6 (reviews stay in the session)** and **G8 (config resolution
  moves out of `package main`)**.
- **Tests.** The fake-facade seam stays. Playwright goes, and nothing
  replaces it one for one. Fyne has a `test` package that drives
  widgets without a window. Gio's widgets can be driven by sending
  events to a layout. Neither replaces a real end-to-end run against a
  built binary, which the plan's Playwright flows (cancel, Ctrl-C,
  reload during a job) cover.

## Widget coverage

From the module sources:

- **Gio core (`gioui.org/widget`)** has buttons, a text editor,
  selectable text, labels, lists, images and drag and drop. It has no
  table, tree or tabs. Gio is immediate mode: the program draws the
  whole screen each frame from its own state. So the view coordination
  that G1 chose Svelte to avoid would be ours to write. The extension
  module `gioui.org/x` was not checked.
- **Fyne (`fyne.io/fyne/v2/widget`)** has a table, list, tree,
  accordion, forms, entries, selectable text, rich text, Markdown, a
  `TextGrid` (monospace text with colour per cell, which fits diffs),
  popups and menus. It is retained mode, with data binding.

The screens in gui.md (Status, Components, Plan and checks,
Sources, Review) are mostly tables, trees and diffs. Fyne covers them
out of the box. Gio does not.

## Accessibility

From a search of the module sources only:

- **Gio** has a `semantic` package, but only its Android backend uses
  it. No screen reader support on desktop was found.
- **Fyne** added an `Accessible` interface in 2.8 (roles: button,
  container, link, text). The desktop driver has Windows support. No
  Linux or macOS support was found.

A browser gives the Svelte plan the platform's screen reader support
with no extra work.

## Release state

- **Gio:** v0.10.0 in May 2026, v0.10.3 on 2026-09-28. It is pre-1.0
  and changes its API in minor versions.
- **Fyne:** v2.8.0 on 2026-07-13, v2.8.2 now. Stable v2 API since 2021.

## Wails (not probed)

Wails v3.0.0 was released on 2026-10-26, and v3.1.0 is the latest.
Wails puts a web frontend in a native webview and binds Go functions
to it directly. That could keep the Svelte frontend and drop G4. But
it still needs Node for the frontend, it adds the Wails CLI to the
build, and on Linux it needs cgo and WebKitGTK. A secondary source
says v3 uses GTK4 and WebKitGTK 6.0, which this machine lacks (it has
`webkit2gtk-4.1`). Whether `go install` can build a Wails v3 app was
not checked.

## Sources

- [Gio newsletter, May 2026 (v0.10.0)](https://gioui.org/news/2026-05)
- [Gio newsletter, September 2026 (v0.10.3)](https://gioui.org/news/2026-09)
- [gioui.org on pkg.go.dev](https://pkg.go.dev/gioui.org)
- [Fyne v2.8 release post](https://fyne.io/blog/2026/07/13/fyne-v2.8-released/)
- [Fyne releases](https://github.com/fyne-io/fyne/releases)
- [Fyne cross-compiling docs](https://docs.fyne.io/started/cross-compiling/)
- [Wails v3.0.0 release post](https://wails.io/blog/wails-v3-released/)
- [Wails releases](https://github.com/wailsapp/wails/releases)
- [BigGo summary of Wails v3](https://finance.biggo.com/news/5cb7c3a9-8295-4aa7-bf62-aeff5d7643d5) (secondary, source of the GTK4 claim)
