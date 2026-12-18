# GPUI as an alternative frontend for dotcrate-ui

> **Status:** Research note, 2026-11-17. Not a plan and not authority.
> [gui.md](../architecture/gui.md) and the ADRs remain authority
> for the GUI.
>
> G1–G8 and "the roadmap" name the decisions of the GUI design and the
> agent config manager roadmap, two plans removed from `docs/plans/` once
> built.
>
> **Subject:** GPUI, the Rust UI framework that Zed is built on, plus
> Longbridge's `gpui-component` widget library.
>
> **Verification:** The crates.io version and the state of Zed issue
> #66275 were checked directly (crates.io API, `gh issue view`). Other
> GPUI claims come from third-party pages and are marked unverified.
> DotCrate claims were checked against this repo. No GPUI code was
> built or run.

## Conclusion

GPUI does not fit `dotcrate-ui` now. The reason is not speed or looks. It
conflicts with three things the repo has already decided: the facade is
a Go package that no other language can call in-process, `dotcrate-ui`
installs with `go install` only (ADR 0013), and a desktop wrapper is
out of scope for the GUI. GPUI's release state adds a fourth, smaller
cost. If the goal is a native window without Node, a Go-native toolkit
is the option to research next (see the last section).

## The language boundary

The facade is `internal/app`, a Go package. The roadmap (Phase 6)
records that Go refuses an import of `internal/app` from another module
path. A Rust program cannot call it at all, so a GPUI client still needs
a Go process that holds the session. Three bridges are possible:

| Bridge | Kept from gui.md | Removed |
| --- | --- | --- |
| The planned HTTP API on 127.0.0.1, with GPUI as the client | G3 (jobs, admission), G6, G7 (API types and golden test) | Almost nothing. G4 (launch token, two secrets, `Host` and `Origin` checks) stays, because any browser on the machine can still reach the port. |
| `dotcrate-ui` speaks JSON over stdin and stdout, started by the GPUI app as a child process | G3, G6, G7 | Most of G4: no port, no token, no browser threat model. |
| Go built as a C shared library (cgo `c-shared`) and linked into the Rust binary | Little | Every facade call becomes hand-written FFI, and two runtimes share one process. Not worth it. |

Each bridge keeps a Go server and adds a complete Rust program on top.
The work the plan does in Go does not shrink. Only the frontend changes
language.

## Conflicts with accepted decisions

- **ADR 0013.** The built frontend is committed so that
  `go install github.com/dboeter/dotcrate/cmd/dotcrate-ui@latest` works, and
  the ADR rejects prebuilt binaries because the repository has no
  release infrastructure. `go install` cannot build a Rust binary. A
  GPUI frontend means either asking users to install cargo and the
  Linux system libraries (Wayland or X11, xkbcommon, GPU headers), or
  building the release infrastructure the ADR rejected. Either way, it
  needs a new ADR that supersedes 0013.
- **Scope.** gui.md lists "a desktop wrapper" as out of scope. A
  native GPUI window is that wrapper.

## GPUI's state, November 2026

- **The crates.io release is stale.** The newest `gpui` on crates.io is
  0.2.2 (checked). Zed issue #66275, opened 2026-10-29, asked for a new
  release and noted that 0.2.2 still has a Windows drag-and-drop crash
  that upstream fixed in November 2025. Zed closed it with: automated
  releases are being worked on, pin a git revision until then. So today
  a project builds GPUI from a git revision of the Zed monorepo, or from
  a community republish.
- **Community republishes exist but are thin.** `gpui-unofficial`
  publishes builds per Zed release tag and says it needs a maintainer.
  Longbridge's `gpui-kit` republishes snapshots as `gpui-pre-*` crates.
- **Unverified:** one third-party analysis (May 2026) says Zed paused
  community-facing GPUI work in February 2026, and that the Linux
  renderer is moving from Blade (Vulkan) to wgpu. Windows uses DirectX 11.
- **Widgets are the strong part.** `gpui-component` (about 12k stars)
  ships in a commercial desktop app, Longbridge Pro. It would cover the
  widgets the GUI needs. It does not help with the language boundary or
  the install path.

## The design machine

The design machine runs WSL2. WSLg is present (`WAYLAND_DISPLAY`,
`DISPLAY`, `/dev/dxg`) and Rust is installed. Whether a GPUI window
renders under WSLg was not tested. The Svelte plan needs only a
browser, and G4 already covers a Windows browser that reaches a server
in WSL2.

## What GPUI would gain

- No Node, no Vite, and no committed `internal/ui/dist/`.
- With the stdin/stdout bridge, most of G4 goes away.
- Part of G5 goes away: no HTML sink can run markup from a component.
  The rest stays. Invalid UTF-8, bidirectional overrides and
  whitespace must still be escaped, so the reviewer sees exactly what
  they approve.

## Option to research next

A Go-native toolkit (for example Gio or Fyne) could import
`internal/app` directly from `cmd/dotcrate-ui`. That removes the HTTP API,
the job protocol over the network, G4 and G7. It does not keep
`go install` free: both toolkits need cgo and window-system headers
on Linux. See [go-native-gui-toolkits.md](go-native-gui-toolkits.md).

## Sources

- [gpui on crates.io](https://crates.io/crates/gpui)
- [zed-industries/zed#66275](https://github.com/zed-industries/zed/issues/66275)
- [gpui-unofficial](https://github.com/gpui-archipelago/gpui-unofficial)
- [longbridge/gpui-kit](https://github.com/longbridge/gpui-kit)
- [longbridge/gpui-component](https://github.com/longbridge/gpui-component)
- [buiy prior-art notes on GPUI](https://github.com/intendednull/buiy/blob/main/docs/prior-art/gpui/README.md) (third-party, source of the unverified claims)
