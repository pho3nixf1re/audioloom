# Audioloom Plan

Audioloom interleaves the chapters of two audiobooks ("tandem read") into a
single M4B, following an explicit chapter order. Chapter boundaries come from
the Audible metadata JSON sidecars (exact ms offsets); ffprobe is used only to
validate and to check codec compatibility.

## Data Files (data/)
- `<Book> - <Narrator>.m4b` — the audiobook (e.g. `Empire of Storms - Elizabeth Evans.m4b`)
- `<Book> - <Narrator>.metadata.json` — Audible metadata sidecar. Authoritative for
  chapter timing via `ChapterInfo`:
  - `ChapterInfo.brandIntroDurationMs`, `ChapterInfo.brandOutroDurationMs`
  - `ChapterInfo.runtime_length_ms`, `is_accurate`
  - `ChapterInfo.chapters[]` — a nested tree. Top-level entries may be either real
    chapters (`chapters: null`) or structural "Part" wrappers (e.g.
    "Part One: The Fire-Bringer") whose `chapters[]` hold the real chapters. Each leaf
    has `title`, `start_offset_ms`, `length_ms` (so end = start + length).
  - Title naming differs by book: EOS = "Chapter 1", "Nightfall"; TOD = "Chapter One",
    "Chapter Twenty-One". Part titles are structural and skipped.
- `tandem_read.csv` — the interleave order plus the Book ID -> file mapping.

## CSV Format (tandem_read.csv)
Header comment lines map Book IDs to their `.m4b` files (the `.metadata.json`
sibling is inferred by swapping the extension). Comment lines start with `#` and
are skipped by the CSV body parser. Body keeps the existing two columns.

```
# EOS=Empire of Storms - Elizabeth Evans.m4b
# TOD=Tower of Dawn - Elizabeth Evans.m4b
Book ID,Chapter
EOS,Nightfall
EOS,1
TOD,1
...
TOD,FIREHEART
```

Paths are resolved relative to the CSV file's directory. The `# id=path` lines
are parsed before the table; the table is read with `encoding/csv` after
stripping comment lines.

## Chapter Reference Matching (match.go)
The CSV chapter cell can be a bare number ("1"), an explicit "Chapter 1", a
spelled-out "Chapter Twenty-One", or a named chapter ("Nightfall", "FIREHEART").
Both sides are normalized before comparison:
- `normalise(s)` — lowercase, strip "chapter", strip punctuation, collapse
  whitespace.
- Number normalization — convert spelled-out numbers ("twenty-one") and bare
  digits to a canonical integer form so "1" == "chapter 1" == "chapter one".
- `similarity(a, b)` — Levenshtein distance normalized to [0,1] for the
  named-chapter fallback (`github.com/agnivade/levenshtein`).
- `matchChapter(csvCell, chapters, threshold)` — first tries normalized
  numeric/exact match; falls back to fuzzy similarity for named chapters.
  Returns the matched leaf chapter, score, and a confidence flag.
- "FIREHEART" note: EOS's Part Two is titled "Fireheart" while the CSV row is
  `TOD,FIREHEART`. Since matching is scoped to the row's book (TOD), this will
  not have a direct TOD chapter and will surface as a low-confidence row in
  validation.

## Metadata Parsing (meta.go) — NEW
- `BookMeta` struct mirroring the needed `ChapterInfo` fields.
- `loadMeta(jsonPath) (BookMeta, error)` — unmarshal the sidecar.
- `flattenChapters(BookMeta) []Chapter` — recursively walk
  `ChapterInfo.chapters`, emitting only leaf chapters (skip Part wrappers), each
  as `Chapter{Title, StartMs, EndMs}` where `EndMs = StartMs + length_ms`.
- Boundaries come directly from the JSON (ms precision); brandIntro/brandOutro
  offsets are already baked into `start_offset_ms`.

## ffprobe Validation (probe.go)
- `probeChapters(path) ([]ProbeChapter, error)` — `ffprobe -print_format json -show_chapters`.
- `probeAudioStream(path) (AudioStream, error)` — codec, sample rate, channels.
- `checkCompatibility(a, b) []string` — human-readable incompatibilities; empty = copy-safe.
- `validateAgainstProbe(jsonChapters, probeChapters) []string` — compares
  chapter counts and boundary offsets (within a tolerance, e.g. 1s); returns
  warnings for divergence. Non-fatal — surfaced in the validation step.

## Validation Step (the user-facing review)
Before any ffmpeg work, print a full resolved table and require interactive confirmation:
- Columns: order #, Book ID, CSV cell, matched chapter title, start–end (mm:ss),
  score, exact/fuzzy/LOW-CONFIDENCE flag.
- Append any ffprobe-vs-JSON divergence warnings and codec-compatibility
  warnings.
- Summary line (total segments, total runtime, count of low-confidence rows).
- Prompt `Proceed? [y/N]` — abort on anything but yes. A `--yes` flag skips the
  prompt for non-interactive use; `--dry-run` prints the table and exits without
  prompting.

## combine.go
- `extractSegment(book, outPath, ch, reencode)` — `ffmpeg -ss <startMs> -to
  <endMs> -i -c copy` (or AAC re-encode if `--reencode`). Times from JSON ms
  offsets.
- `buildConcatList(segments, tmpDir) string` — writes the ffmpeg concat list
  file.
- `buildFFMetadata(segments) string` — cumulative timestamps, one `[CHAPTER]` block per
  segment; titles from the matched JSON chapter, falling back to the CSV cell.
- `combine(concatList, metadataPath, output, reencode)` — concat → inject
  metadata.
- `cleanup(tmpDir)` — deferred temp removal.

## main.go
CLI flags:

```
--order   tandem_read.csv     (book mapping + order; default data/tandem_read.csv)
--output  combined.m4b
--reencode            (flag, default false)
--fuzzy-threshold     (float, default 0.80)
--yes                 (flag, skip the confirm prompt)
--dry-run             (flag, print validation table and exit)
--verbose             (flag, default false)
```

Orchestration order:
1. Parse flags; parse CSV header mapping + body; resolve & validate file
   existence (each `.m4b` and inferred `.metadata.json`).
2. `loadMeta` + `flattenChapters` for each book; `probeAudioStream` both;
   optionally `probeChapters` for validation.
3. `checkCompatibility` — record warnings; abort if mismatched and `--reencode`
   unset.
4. Resolve every CSV row via `matchChapter`; `validateAgainstProbe`.
5. Print the validation table + warnings; prompt `[y/N]` (unless `--yes`); exit
   on `--dry-run`.
6. Extract segments to a temp dir (boundaries from JSON ms).
7. Concat → inject metadata → output.
8. Cleanup.

## Dependencies
Go stdlib (`os/exec`, `encoding/csv`, `encoding/json`, `flag`, `bufio` for the
prompt) plus one fuzzy lib `github.com/agnivade/levenshtein` for named-chapter
fallback. No cobra.

## Nix Flake
Dev shell provides `go` + `ffmpeg`. `packages` output builds the binary via
`buildGoModule`; cross targets (linux/amd64, darwin/amd64, darwin/arm64) as
named outputs setting `GOOS`/`GOARCH`.

## Files
- `flake.nix` — dev shell + build
- `go.mod` — module definition
- `main.go` — CLI parsing, orchestration, validation prompt
- `meta.go` — metadata JSON load + chapter flattening (NEW)
- `probe.go` — ffprobe wrappers, compatibility + boundary validation
- `match.go` — normalized + fuzzy chapter matching
- `combine.go` — extraction, concat, metadata, cleanup
