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
// outPath.
//
// Stream-copy mode (reencode=false): uses fast input seeking (-ss/-to before
// -i) and copies the raw AAC packets. Only valid when both source books have
// compatible codec/sample-rate (enforced by checkCompatibility).
//
// Re-encode mode (reencode=true): uses fast input seeking for position, then
// decodes and re-encodes to AAC-LC at 44100 Hz / 128 kbps. Normalising to a
// single sample rate here is essential — mixing 22050 Hz and 44100 Hz packets
// in the concat demuxer causes decoder errors at segment boundaries.
// The combine step can then stream-copy all segments without a second encode.
func extractSegment(inputPath, outPath string, ch Chapter, reencode bool) error {
	dur := ch.EndMs - ch.StartMs
	var args []string
	if reencode {
		args = []string{
			"-y",
			"-ss", fmt.Sprintf("%dms", ch.StartMs),
			"-i", inputPath,
			"-t", fmt.Sprintf("%dms", dur),
			"-map", "0:a",
			"-c:a", "aac",
			"-ar", "44100",
			"-b:a", "128k",
			outPath,
		}
	} else {
		args = []string{
			"-y",
			"-ss", fmt.Sprintf("%dms", ch.StartMs),
			"-to", fmt.Sprintf("%dms", ch.EndMs),
			"-i", inputPath,
			"-map", "0:a",
			"-c", "copy",
			outPath,
		}
	}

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

// escapeFfmetadata escapes characters that have special meaning inside an
// FFMETADATA1 value: backslash, equals, semicolon, hash, and newline.
func escapeFfmetadata(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `=`, `\=`)
	s = strings.ReplaceAll(s, `;`, `\;`)
	s = strings.ReplaceAll(s, `#`, `\#`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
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
			start, end, escapeFfmetadata(title),
		)
	}
	return sb.String()
}

// combine concatenates all pre-processed segments and injects chapter
// metadata into the final M4B.
//
// Segments are always stream-copied here. When --reencode was used,
// extractSegment already normalised every segment to AAC-LC 44100 Hz so the
// concat demuxer sees a homogeneous stream and no second encode is needed.
// When stream-copy was used, checkCompatibility already confirmed the sources
// are codec/rate compatible.
func combine(concatList, metadataPath, output string) error {
	args := []string{
		"-y",
		"-f", "concat",
		"-safe", "0",
		"-i", concatList,
		"-i", metadataPath,
		"-map", "0:a",
		"-map_metadata", "1",
		"-map_chapters", "1",
		"-c", "copy",
		"-movflags", "+faststart",
		"-brand", "isom",
		output,
	}

	cmd := exec.Command("ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg combine: %w\n%s", err, string(out))
	}
	return nil
}

// injectChapters writes chapter markers from a pre-built FFMETADATA1 file
// into an existing M4B without re-encoding any audio. Because ffmpeg cannot
// read and write the same file simultaneously, the output is written to a
// temporary sibling file and then atomically renamed over outputPath.
func injectChapters(inputPath, metadataPath, outputPath string) error {
	tmp := outputPath + ".tmp.m4b"
	args := []string{
		"-y",
		"-i", inputPath,
		"-i", metadataPath,
		"-map", "0:a",
		"-map_metadata", "1",
		"-map_chapters", "1",
		"-c", "copy",
		"-movflags", "+faststart",
		"-brand", "isom",
		tmp,
	}

	cmd := exec.Command("ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("ffmpeg inject chapters: %w\n%s", err, string(out))
	}
	return os.Rename(tmp, outputPath)
}

// cleanup removes the temporary directory tree.
func cleanup(tmpDir string) {
	_ = os.RemoveAll(tmpDir)
}
