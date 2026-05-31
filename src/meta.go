package main

import (
	"encoding/json"
	"os"
)

// rawChapter mirrors the nested JSON structure in ChapterInfo.chapters.
type rawChapter struct {
	Title         string       `json:"title"`
	StartOffsetMs int64        `json:"start_offset_ms"`
	LengthMs      int64        `json:"length_ms"`
	Chapters      []rawChapter `json:"chapters"`
}

// chapterInfoJSON mirrors the ChapterInfo object in the sidecar.
type chapterInfoJSON struct {
	BrandIntroDurationMs int64        `json:"brandIntroDurationMs"`
	BrandOutroDurationMs int64        `json:"brandOutroDurationMs"`
	Chapters             []rawChapter `json:"chapters"`
	IsAccurate           bool         `json:"is_accurate"`
	RuntimeLengthMs      int64        `json:"runtime_length_ms"`
}

// bookMetaJSON is the top-level sidecar document.
type bookMetaJSON struct {
	Title       string          `json:"title"`
	ChapterInfo chapterInfoJSON `json:"ChapterInfo"`
}

// BookMeta holds parsed metadata for a single audiobook.
type BookMeta struct {
	Title                string
	BrandIntroDurationMs int64
	BrandOutroDurationMs int64
	RuntimeLengthMs      int64
	IsAccurate           bool
	// Chapters contains only leaf chapters (Part wrappers are skipped).
	Chapters []Chapter
}

// Chapter is a single leaf chapter with millisecond-precise boundaries.
type Chapter struct {
	Title   string
	StartMs int64
	EndMs   int64 // StartOffsetMs + LengthMs
}

// loadMeta reads and parses an Audible metadata JSON sidecar.
func loadMeta(jsonPath string) (BookMeta, error) {
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		return BookMeta{}, err
	}
	var raw bookMetaJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return BookMeta{}, err
	}
	var chapters []Chapter
	for _, rc := range raw.ChapterInfo.Chapters {
		chapters = append(chapters, flattenRaw(rc)...)
	}
	return BookMeta{
		Title:                raw.Title,
		BrandIntroDurationMs: raw.ChapterInfo.BrandIntroDurationMs,
		BrandOutroDurationMs: raw.ChapterInfo.BrandOutroDurationMs,
		RuntimeLengthMs:      raw.ChapterInfo.RuntimeLengthMs,
		IsAccurate:           raw.ChapterInfo.IsAccurate,
		Chapters:             chapters,
	}, nil
}

// flattenRaw recursively walks a rawChapter tree and returns only leaf
// chapters (those with a nil/empty Chapters slice). Part wrappers
// (e.g. "Part One: The Fire-Bringer") are silently skipped; their
// children are still collected.
func flattenRaw(rc rawChapter) []Chapter {
	if len(rc.Chapters) == 0 {
		// Leaf chapter.
		return []Chapter{{
			Title:   rc.Title,
			StartMs: rc.StartOffsetMs,
			EndMs:   rc.StartOffsetMs + rc.LengthMs,
		}}
	}
	var result []Chapter
	for _, child := range rc.Chapters {
		result = append(result, flattenRaw(child)...)
	}
	return result
}
