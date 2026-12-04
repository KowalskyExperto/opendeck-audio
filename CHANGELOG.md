# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Common Changelog](https://common-changelog.org/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## 0.2.1 - 2026-12-04

### Added

- Add Linux `.desktop` entry indexing (`Name`, `Exec`, `StartupWMClass`, and filename stem) and dynamic discovery of installed icon themes for reliable application icon resolution
- Add prefix and reverse-DNS fallback matching for variant and AUR package icons (such as `brave-origin`)

### Fixed

- Unwrap `PipeWire ALSA [...]` stream names cleanly instead of displaying truncated `PipeWire A...` labels

## 0.2.0 - 2026-12-04

### Added

- Add `install-profile` subcommand, `scripts/install-profile.sh`, and `make install-profile` target to generate and install a complete 32-key Stream Deck XL profile directly into OpenDeck
- Add support for both `back7` (7 dynamic app columns plus top-left Switch Profile return key) and `full8` (all 8 columns as dynamic app strips) layouts

### Fixed

- Align Property Inspector live state and global settings messages (`requestState`, `refreshAudio`, `updateGlobalSettings`, and `longPress`) with the Go plugin runtime

## 0.1.0 - 2026-12-03

_Initial release._

### Added

- Add native zero-dependency Go plugin for OpenDeck (`com.kowalsky.opendeck-audio.sdPlugin`) targeting Linux PipeWire and PulseAudio
- Add real-time audio stream discovery via `pactl subscribe` so applications appear when generating audio and disappear when silent or closed
- Add configurable grace period before paused or stopped applications disappear from their slots
- Add automatic `(row, column)` Auto-Slot alignment for Stream Deck XL channel strips without manual slot numbering
- Add `App: Mute & Info`, `App: Volume +`, and `App: Volume -` actions with hold-to-repeat ramping and long-press volume reset
- Add `Apps: Previous Page` and `Apps: Next Page` pagination actions with automatic page-size detection and clamping
- Add `System: Master / Mic` action for controlling the default output sink and microphone source
- Add Linux XDG icon resolver with in-memory caching and dynamic 144x144 SVG key rendering
- Add OpenDeck Property Inspector UI with per-key settings, global mixer settings, and live active-apps status
- Add install, uninstall, and `.streamDeckPlugin` packaging scripts with native and Flatpak OpenDeck detection
