---
status: accepted
---

# The default config directory on a Mac is the one of Linux

[ADR 0005](0005-the-config-directory-is-plain-files-dotcrate-needs-no-git.md)
made `os.UserConfigDir()/dotcrate` the default config directory. On a Mac, Go
answers `~/Library/Application Support` there. No release had a build for macOS
yet, and ADR 0005 does not weigh that path.

People work in a config directory: they open it in an editor, type its path in a
terminal, and may keep it in git. macOS hides `~/Library` in Finder, and the
space in `Application Support` needs quotes in a shell. So the default on a Mac
is now the one of Linux: `$XDG_CONFIG_HOME/dotcrate` if that variable is set,
else `~/.config/dotcrate`. On Windows it stays `%AppData%\dotcrate`.
`$DOTCRATE_CONFIG` and a manifest in the current directory still come first.

## Considered options

- **Keep Go's answer.** Apple means `Application Support` for files that an
  application creates, its configuration included. A person writes the files of
  a DotCrate config by hand. Rejected.
- **Look in both directories.** A Mac could then hold two configs, and an
  install from the wrong one removes what the other placed. Rejected.

## Consequences

- The docs name one path for Linux and macOS.
- Someone who built DotCrate from source on a Mac moves the directory to the new
  place, or sets `DOTCRATE_CONFIG`.
- This comes before the first release with a build for macOS, because a later
  move would leave people's configs behind.
