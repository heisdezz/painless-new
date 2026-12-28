# Painless

Painless is a native desktop media organizer for external drives built in Go with [MyGo](https://github.com/egoist/mygo) and [Onevra](https://github.com/oneo-me/onevra). It indexes photos and videos into a portable SQLite catalog (`.media_library.db`) that lives on the drive itself, so your library travels with the media.

## Install

### Linux

```sh
curl -fsSL https://raw.githubusercontent.com/heisdezz/painless-new/main/scripts/linux-install.sh | sh
```

The script fetches the newest release from GitHub and chooses the right install method for your system:

- **Debian/Ubuntu:** installs the `.deb` with `apt` (via `sudo`), resolving dependencies and registering the app system-wide.
- **Arch Linux and other distributions:** installs the `.tar.gz` into `~/.local` using the release's `install.sh`, registers the desktop entry, and links `~/.local/bin/painless` (no root required).

Useful options:

```sh
./scripts/linux-install.sh --version v0.2.0   # install a specific release
./scripts/linux-install.sh --method archive   # force the user-scoped archive
./scripts/linux-install.sh --dry-run          # show what would be installed
```

Check the installed version from a terminal:

```sh
painless --version
```

Only `linux/amd64` builds are published for Linux at the moment.

### macOS and Windows

GitHub Actions publishes macOS (universal `.dmg`) and Windows (x64 `.exe`) builds on every versioned release. Download the installer from the [Releases page](https://github.com/heisdezz/painless-new/releases) or build from source.

## Build from source

```sh
go tool mygo build
```

Output is written to `build/` as configured in `mygo.json`.

## Development

```sh
go tool mygo dev              # live-reload desktop preview
go tool mygo vet .            # MyGo UI lifetime + Go vet checks
CGO_ENABLED=0 go test ./...   # full headless test suite
go test -race ./...           # race detector check
gofmt -l .                    # formatting check
```

## Documentation

See the living documentation tree under [`docs/`](docs/README.md), including [Implementation Status](docs/implementation/status.md), [Architecture](docs/architecture.md), and [Configuration & On-Drive Layout](docs/configuration.md).
