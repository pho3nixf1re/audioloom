package main

import (
	"bufio"
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	orderPath := flag.String("order", "",
		"path to the tandem read CSV (book mapping + chapter order)")
	output := flag.String("output", "combined.m4b",
		"output M4B file path")
	reencode := flag.Bool("reencode", false,
		"re-encode audio to AAC instead of stream-copying")
	fuzzyThreshold := flag.Float64("fuzzy-threshold", 0.80,
		"minimum similarity score for fuzzy chapter matching")
	yes := flag.Bool("yes", false,
		"skip the confirmation prompt (non-interactive use)")
	dryRun := flag.Bool("dry-run", false,
		"print the validation table and exit without processing")
	chaptersOnly := flag.Bool("chapters-only", false,
		"inject chapter markers into an existing output file without re-encoding audio")
	verbose := flag.Bool("verbose", false,
		"print extra progress information")

	flag.Usage = usage
	flag.Parse()

	if len(os.Args) == 1 {
		usage()
		os.Exit(0)
	}

	if *orderPath == "" {
		fmt.Fprintln(os.Stderr, "audioloom: --order is required")
		fmt.Fprintln(os.Stderr, "Run audioloom --help for usage.")
		os.Exit(1)
	}

	if err := run(*orderPath, *output, *reencode, *fuzzyThreshold, *yes, *dryRun, *chaptersOnly, *verbose); err != nil {
		fmt.Fprintf(os.Stderr, "audioloom: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `audioloom — interleave two audiobook chapter streams into a single M4B

USAGE
  audioloom [flags]

FLAGS
  --order string (required)
        path to the tandem read CSV containing the book mapping and
        chapter order
  --output string
        output M4B file path (default "combined.m4b")
  --reencode
        re-encode audio to AAC instead of stream-copying; required when
        the two source files have different codecs or sample rates
  --fuzzy-threshold float
        minimum similarity score [0–1] for fuzzy chapter name matching
        (default 0.80)
  --dry-run
        print the resolved chapter table and exit without writing files
  --chapters-only
        inject chapter markers into an existing --output file without
        re-encoding or re-extracting any audio; useful when the combined
        file already exists but has missing or incorrect chapter metadata
  --yes
        skip the confirmation prompt (for non-interactive / scripted use)
  --verbose
        print ffprobe and per-segment extraction progress
  --help
        show this help text

EXAMPLES
  # Preview the chapter order without producing any output
  audioloom --order ~/books/tandem_read.csv --dry-run --reencode

  # Produce the combined M4B (prompts for confirmation)
  audioloom --order ~/books/tandem_read.csv --reencode --output ~/books/combined.m4b

  # Non-interactive run
  audioloom --order ~/books/tandem_read.csv --reencode --yes --output ~/books/combined.m4b

  # Re-inject chapter markers into an existing combined file
  audioloom --order ~/books/tandem_read.csv --chapters-only --output ~/books/combined.m4b

CSV FORMAT
  The CSV must begin with comment lines that map short IDs to .m4b files,
  followed by a two-column table of (Book ID, Chapter):

    # EOS=Empire of Storms - Elizabeth Evans.m4b
    # TOD=Tower of Dawn - Elizabeth Evans.m4b
    Book ID,Chapter
    EOS,Nightfall
    EOS,1
    TOD,1
    ...

  The matching .metadata.json sidecar for each book is inferred
  automatically. Paths are resolved relative to the CSV file.

`)
}

func run(
	orderPath, output string,
	reencode bool,
	fuzzyThreshold float64,
	yes, dryRun, chaptersOnly, verbose bool,
) error {
	// ── Step 1: parse CSV ────────────────────────────────────────────────────
	bookPaths, rows, err := parseCSV(orderPath)
	if err != nil {
		return fmt.Errorf("parse CSV %q: %w", orderPath, err)
	}
	if len(bookPaths) == 0 {
		return fmt.Errorf(
			"no book-ID mappings found in %q\n"+
				"  Add comment lines like:  # EOS=Empire of Storms - Elizabeth Evans.m4b",
			orderPath,
		)
	}
	csvDir := filepath.Dir(orderPath)

	// Resolve and validate file paths.
	bookM4B := make(map[string]string)      // id → absolute .m4b path
	bookMetaPath := make(map[string]string) // id → absolute .metadata.json path
	for id, relPath := range bookPaths {
		m4b := filepath.Join(csvDir, relPath)
		meta := strings.TrimSuffix(m4b, filepath.Ext(m4b)) + ".metadata.json"
		if _, err := os.Stat(m4b); err != nil {
			return fmt.Errorf("book %s: M4B not found: %s", id, m4b)
		}
		if _, err := os.Stat(meta); err != nil {
			return fmt.Errorf("book %s: metadata sidecar not found: %s", id, meta)
		}
		bookM4B[id] = m4b
		bookMetaPath[id] = meta
	}

	// Ensure every book ID referenced in the body rows is mapped.
	for i, row := range rows {
		if _, ok := bookM4B[row[0]]; !ok {
			return fmt.Errorf("CSV row %d: unknown book ID %q (not declared in header comments)", i+2, row[0])
		}
	}

	// ── Step 2: load metadata ────────────────────────────────────────────────
	metas := make(map[string]BookMeta)
	for id := range bookM4B {
		bm, err := loadMeta(bookMetaPath[id])
		if err != nil {
			return fmt.Errorf("load metadata for %s: %w", id, err)
		}
		metas[id] = bm
		if verbose {
			fmt.Printf("[%s] \"%s\" — %d chapters loaded\n", id, bm.Title, len(bm.Chapters))
		}
	}

	// ── Steps 3–3a: codec probe + compatibility (skipped for chapters-only) ──
	var compatWarnings []string
	if !chaptersOnly {
		streams := make(map[string]AudioStream)
		for id, m4bPath := range bookM4B {
			s, err := probeAudioStream(m4bPath)
			if err != nil {
				return fmt.Errorf("probe audio stream for %s: %w", id, err)
			}
			streams[id] = s
			if verbose {
				fmt.Printf("[%s] codec=%s  sample_rate=%s  channels=%d\n",
					id, s.CodecName, s.SampleRate, s.Channels)
			}
		}
		if len(streams) >= 2 {
			ids := sortedKeys(streams)
			for i := 0; i < len(ids)-1; i++ {
				for j := i + 1; j < len(ids); j++ {
					ws := checkCompatibility(streams[ids[i]], streams[ids[j]])
					for _, w := range ws {
						compatWarnings = append(compatWarnings,
							fmt.Sprintf("%s vs %s: %s", ids[i], ids[j], w))
					}
				}
			}
		}
		if len(compatWarnings) > 0 && !reencode {
			return fmt.Errorf(
				"incompatible audio streams — re-run with --reencode to transcode:\n  %s",
				strings.Join(compatWarnings, "\n  "),
			)
		}
	}

	// ── Step 4: match every CSV row to a chapter ─────────────────────────────
	resolved := make([]ResolvedRow, 0, len(rows))
	lowConfCount := 0
	for i, row := range rows {
		bookID := row[0]
		csvCell := row[1]
		bm := metas[bookID]

		mr, ok := matchChapter(csvCell, bm.Chapters, fuzzyThreshold)
		if !ok {
			return fmt.Errorf("row %d: book %s has no chapters", i+1, bookID)
		}
		if mr.LowConf {
			lowConfCount++
		}
		resolved = append(resolved, ResolvedRow{
			Order:    i + 1,
			BookID:   bookID,
			CSVCell:  csvCell,
			BookPath: bookM4B[bookID],
			Match:    mr,
		})
	}

	// Optionally compare against ffprobe chapter list (non-fatal).
	var probeWarnings, probeInfo []string
	for id, m4bPath := range bookM4B {
		pChapters, err := probeChapters(m4bPath)
		if err != nil {
			if verbose {
				fmt.Printf("[%s] ffprobe -show_chapters failed: %v\n", id, err)
			}
			continue
		}
		bm := metas[id]
		ws, info := validateAgainstProbe(bm.Chapters, pChapters, bm.BrandIntroDurationMs, 1000)
		for _, w := range ws {
			probeWarnings = append(probeWarnings, fmt.Sprintf("[%s] %s", id, w))
		}
		for _, s := range info {
			probeInfo = append(probeInfo, fmt.Sprintf("[%s] %s", id, s))
		}
	}

	// ── Step 5: validation table + confirmation ───────────────────────────────
	printValidationTable(resolved, compatWarnings, probeWarnings, probeInfo, lowConfCount)

	if dryRun {
		return nil
	}

	if !yes {
		fmt.Print("\nProceed? [y/N] ")
		reader := bufio.NewReader(os.Stdin)
		answer, _ := reader.ReadString('\n')
		answer = strings.TrimSpace(strings.ToLower(answer))
		if answer != "y" && answer != "yes" {
			fmt.Fprintln(os.Stderr, "Aborted.")
			return nil
		}
	}

	// ── Steps 6–8: build metadata file (shared by both paths) ────────────────
	tmpDir, err := os.MkdirTemp("", "audioloom-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer cleanup(tmpDir)

	metadataContent := buildFFMetadata(resolved)
	metadataPath := filepath.Join(tmpDir, "metadata.ffmeta")
	if err := os.WriteFile(metadataPath, []byte(metadataContent), 0o644); err != nil {
		return fmt.Errorf("write ffmetadata: %w", err)
	}

	// ── Chapters-only path ────────────────────────────────────────────────────
	if chaptersOnly {
		if _, err := os.Stat(output); err != nil {
			return fmt.Errorf("--chapters-only requires an existing file, but %q was not found", output)
		}
		if verbose {
			fmt.Printf("Injecting %d chapter markers → %s\n", len(resolved), output)
		}
		if err := injectChapters(output, metadataPath, output); err != nil {
			return fmt.Errorf("inject chapters: %w", err)
		}
		fmt.Printf("Done → %s\n", output)
		return nil
	}

	// ── Full encode path ──────────────────────────────────────────────────────
	segmentPaths := make([]string, 0, len(resolved))
	for i, row := range resolved {
		segPath := filepath.Join(tmpDir, fmt.Sprintf("seg_%04d.m4a", i))
		if verbose {
			fmt.Printf("[%d/%d] Extracting %s %q …\n",
				i+1, len(resolved), row.BookID, row.Match.Chapter.Title)
		}
		if err := extractSegment(row.BookPath, segPath, row.Match.Chapter, reencode); err != nil {
			return fmt.Errorf("segment %d (%s %q): %w",
				i+1, row.BookID, row.CSVCell, err)
		}
		segmentPaths = append(segmentPaths, segPath)
	}

	concatList, err := buildConcatList(segmentPaths, tmpDir)
	if err != nil {
		return fmt.Errorf("build concat list: %w", err)
	}

	if verbose {
		fmt.Printf("Combining %d segments → %s\n", len(segmentPaths), output)
	}
	if err := combine(concatList, metadataPath, output); err != nil {
		return fmt.Errorf("combine: %w", err)
	}

	fmt.Printf("Done → %s\n", output)
	return nil
}

// parseCSV reads the tandem_read CSV. Lines beginning with '#' are parsed
// for "# ID=path" book-mapping declarations before the CSV body is decoded.
func parseCSV(path string) (bookPaths map[string]string, rows [][]string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	bookPaths = make(map[string]string)
	var bodyLines []string

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			// Attempt to parse "# ID=path"
			content := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
			if idx := strings.IndexByte(content, '='); idx > 0 {
				id := strings.TrimSpace(content[:idx])
				p := strings.TrimSpace(content[idx+1:])
				if id != "" && p != "" {
					bookPaths[id] = p
				}
			}
			continue
		}
		bodyLines = append(bodyLines, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, err
	}

	r := csv.NewReader(strings.NewReader(strings.Join(bodyLines, "\n")))
	records, err := r.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("parse CSV body: %w", err)
	}

	// Skip the header row ("Book ID", "Chapter").
	if len(records) > 0 && strings.EqualFold(strings.TrimSpace(records[0][0]), "book id") {
		records = records[1:]
	}

	// Validate column count.
	for i, rec := range records {
		if len(rec) < 2 {
			return nil, nil, fmt.Errorf("row %d: expected 2 columns, got %d", i+2, len(rec))
		}
	}

	return bookPaths, records, nil
}

// printValidationTable writes the resolved chapter table and any warnings to
// stdout.
func printValidationTable(
	rows []ResolvedRow,
	compatWarnings, probeWarnings, probeInfo []string,
	lowConfCount int,
) {
	const (
		colW = 120
		sep  = "─"
	)

	fmt.Printf("\n%-5s  %-6s  %-22s  %-38s  %-19s  %-6s  %s\n",
		"#", "Book", "CSV Cell", "Matched Chapter", "Time (mm:ss–mm:ss)", "Score", "Flag")
	fmt.Println(strings.Repeat(sep, colW))

	var totalMs int64
	for _, row := range rows {
		ch := row.Match.Chapter
		dur := ch.EndMs - ch.StartMs
		totalMs += dur

		flag := "exact"
		if !row.Match.Exact {
			flag = "fuzzy"
		}
		if row.Match.LowConf {
			flag = "LOW-CONFIDENCE"
		}

		startSec := ch.StartMs / 1000
		endSec := ch.EndMs / 1000
		timeStr := fmt.Sprintf("%d:%02d–%d:%02d",
			startSec/60, startSec%60, endSec/60, endSec%60)

		fmt.Printf("%-5d  %-6s  %-22s  %-38s  %-19s  %-6.2f  %s\n",
			row.Order, row.BookID,
			truncate(row.CSVCell, 22),
			truncate(row.Match.Chapter.Title, 38),
			timeStr, row.Match.Score, flag,
		)
	}

	fmt.Println(strings.Repeat(sep, colW))

	totalSec := totalMs / 1000
	fmt.Printf("Summary: %d segments, total runtime %d:%02d:%02d, %d low-confidence match(es)\n",
		len(rows),
		totalSec/3600, (totalSec%3600)/60, totalSec%60,
		lowConfCount,
	)

	if len(compatWarnings) > 0 {
		fmt.Println("\nCodec compatibility warnings:")
		for _, w := range compatWarnings {
			fmt.Printf("  ! %s\n", w)
		}
	}
	if len(probeWarnings) > 0 {
		fmt.Println("\nffprobe vs metadata divergence warnings:")
		for _, w := range probeWarnings {
			fmt.Printf("  ! %s\n", w)
		}
	}
	if len(probeInfo) > 0 {
		fmt.Println("\nffprobe structural markers (informational, not extracted):")
		for _, s := range probeInfo {
			fmt.Printf("  i %s\n", s)
		}
	}
}

// truncate clips s to maxLen runes, appending "…" when clipped.
func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}

// sortedKeys returns the keys of m in sorted order.
func sortedKeys(m map[string]AudioStream) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
