# Audioloom

Interleaves the chapters of two audiobooks into a single M4B ("tandem read"),
following an explicit chapter order defined in a CSV file. Chapter boundaries
are taken from Audible metadata JSON sidecars; ffprobe is used only for codec
validation.

## Getting started

Download the binary for your platform from the [releases page](https://github.com/pho3nixf1re/audioloom/releases/latest):

| Platform | File |
|---|---|
| Linux (x86-64) | `audioloom-linux-amd64` |
| macOS (Apple Silicon) | `audioloom-darwin-arm64` |
| macOS (Intel) | `audioloom-darwin-amd64` |

> **Windows:** use a WSL session and download the Linux binary.

After downloading, make the file executable and optionally move it onto your PATH:

```sh
chmod +x audioloom-linux-amd64
mv audioloom-linux-amd64 ~/.local/bin/audioloom   # or any directory on your PATH
```

You also need **ffmpeg** installed on your system:

```sh
# Debian / Ubuntu / WSL
sudo apt install ffmpeg

# macOS (Homebrew)
brew install ffmpeg
```

That's it — skip to [Data layout](#data-layout) to get started.


## Usage


```sh
# Preview the resolved chapter table without producing any output
audioloom --order ~/books/tandem_read.csv --dry-run

# Same, but silence the codec-incompatibility error (books have different
# sample rates and will be re-encoded anyway)
audioloom --order ~/books/tandem_read.csv --dry-run --reencode

# Produce the combined M4B, prompting for confirmation first
audioloom --order ~/books/tandem_read.csv --reencode --output ~/books/combined.m4b

# Skip the confirmation prompt (useful in scripts)
audioloom --order ~/books/tandem_read.csv --reencode --yes --output ~/books/combined.m4b
```

> If you built from source and haven't placed the binary on your PATH, prefix
> commands with the path (e.g. `./build/audioloom --order ...`).

### All flags

| Flag | Default | Description |
|---|---|---|
| `--order` | *(required)* | Path to the tandem-read CSV |
| `--output` | `combined.m4b` | Output file path |
| `--reencode` | false | Re-encode audio to AAC (required when the two books have different codecs or sample rates) |
| `--fuzzy-threshold` | `0.80` | Minimum similarity score for fuzzy chapter name matching |
| `--yes` | false | Skip the `[y/N]` confirmation prompt |
| `--dry-run` | false | Print the validation table and exit without writing any files |
| `--verbose` | false | Print ffprobe and extraction progress |


### Data files layout

Place files in `data/` (or any directory) and add `# ID=filename` mapping
comments at the top of the CSV:

```
# EOS=Empire of Storms - Elizabeth Evans.m4b
# TOD=Tower of Dawn - Elizabeth Evans.m4b
Book ID,Chapter
EOS,Nightfall
EOS,1
TOD,1
...
```

The `.metadata.json` sidecar for each book is inferred automatically by
replacing the `.m4b` extension. Paths are resolved relative to the CSV file.


## Developing and building from source

### Requirements

- **Go** 1.22+
- **ffmpeg** / **ffprobe**

> **Windows:** use a WSL session and follow the Linux instructions below.

### With Nix flakes

```sh
nix develop        # enter a shell with go + ffmpeg pre-configured
```

All commands below can then be run directly. To build and stage release
binaries into `build/`:

```sh
# Native binary for the current host
go build -o build/audioloom ./src

# Cross-compile all release targets at once
GOOS=linux  GOARCH=amd64 go build -o build/audioloom-linux-amd64 ./src
GOOS=darwin GOARCH=amd64 go build -o build/audioloom-darwin-amd64 ./src
GOOS=darwin GOARCH=arm64 go build -o build/audioloom-darwin-arm64 ./src
```

### Without Nix (Linux / macOS)

Install Go and ffmpeg through your system package manager, for example:

```sh
# Debian / Ubuntu
sudo apt install golang ffmpeg

# macOS (Homebrew)
brew install go ffmpeg
```

Fetch Go dependencies, then build into `build/`:

```sh
go mod download

# Native binary for the current host
go build -o build/audioloom ./src

# Cross-compile all release targets at once
GOOS=linux  GOARCH=amd64 go build -o build/audioloom-linux-amd64 ./src
GOOS=darwin GOARCH=amd64 go build -o build/audioloom-darwin-amd64 ./src
GOOS=darwin GOARCH=arm64 go build -o build/audioloom-darwin-arm64 ./src
```
