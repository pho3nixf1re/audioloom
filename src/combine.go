package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ResolvedRow is one output segment: a matched chapter together with the
// source M4B path and the original CSV values for display / naming.
type ResolvedRow struct {
	Order    int    // 1-based position in the output
	BookID   string // e.g. "EOS"
	CSVCell  string // raw value from the CSV "Chapter" column
	BookPath string // absolute path to the source .m4b
	Match    MatchResult
}

// extractSegment cuts one chapter out of a source M4B and writes it to
// outPath. -ss/-to are used as input options (fast seeking); with
// --reencode the audio is transcoded to 128 kbps AAC, otherwise the
// stream is copied without decoding.
func extractSegment(inputPath, outPath string, ch Chapter, reencode bool) error {
	args := []string{
		"-y",
		"-ss", fmt.Sprintf("%dms", ch.StartMs),
		"-to", fmt.Sprintf("%dms", ch.EndMs),
		"-i", inputPath,
		"-map", "0:a", // audio only — skip embedded cover art / video streams
	}
	if reencode {
		args = append(args, "-c:a", "aac", "-b:a", "128k")
	} else {
		args = append(args, "-c", "copy")
	}
	args = append(args, outPath)

	cmd := exec.Command("ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg extract %q: %w\n%s", ch.Title, err, string(out))
	}
	return nil
}

// buildConcatList writes an ffmpeg concat list file and returns its path.
// All segment paths are stored as absolute paths so that -safe 0 is
// the only required flag.
func buildConcatList(segmentPaths []string, tmpDir string) (string, error) {
	listPath := filepath.Join(tmpDir, "concat.txt")

	var sb strings.Builder
	sb.WriteString("ffconcat version 1.0\n")
	for _, p := range segmentPaths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", fmt.Errorf("abs path for %q: %w", p, err)
		}
		// Single-quote the path; escape any literal single-quote inside.
		escaped := strings.ReplaceAll(abs, "'", "'\\''")
		fmt.Fprintf(&sb, "file '%s'\n", escaped)
	}

	if err := os.WriteFile(listPath, []byte(sb.String()), 0o644); err != nil {
		return "", fmt.Errorf("write concat list: %w", err)
	}
	return listPath, nil
}

// buildFFMetadata produces an FFMETADATA1 file body.
// Chapter timestamps are cumulative: each segment's duration is taken from
// the JSON ms offsets (EndMs − StartMs) and laid end-to-end starting at 0.
// The chapter title is the matched JSON chapter title, falling back to the
// raw CSV cell when the title is empty.
func buildFFMetadata(rows []ResolvedRow) string {
	var sb strings.Builder
	sb.WriteString(";FFMETADATA1\n\n")

	var cursor int64
	for _, row := range rows {
		ch := row.Match.Chapter
		dur := ch.EndMs - ch.StartMs
		start := cursor
		end := cursor + dur
		cursor = end

		title := ch.Title
		if title == "" {
			title = row.CSVCell
		}

		fmt.Fprintf(&sb,
			"[CHAPTER]\nTIMEBASE=1/1000\nSTART=%d\nEND=%d\ntitle=%s\n\n",
			start, end, title,
		)
	}
	return sb.String()
}

// combine runs the two-step ffmpeg combine pass:
//  1. Concat all segments via the concat demuxer.
//  2. Inject the FFMETADATA1 chapter file as output metadata.
func combine(concatList, metadataPath, output string, reencode bool) error {
	args := []string{
		"-y",
		"-f", "concat",
		"-safe", "0",
		"-i", concatList,
		"-i", metadataPath,
		"-map", "0:a",
		"-map_metadata", "1",
	}
	if reencode {
		args = append(args, "-c:a", "aac", "-b:a", "128k")
	} else {
		args = append(args, "-c", "copy")
	}
	args = append(args, output)

	cmd := exec.Command("ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg combine: %w\n%s", err, string(out))
	}
	return nil
}

// cleanup removes the temporary directory tree.
func cleanup(tmpDir string) {
	_ = os.RemoveAll(tmpDir)
}
