package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
)

// ProbeChapter is a chapter entry as returned by ffprobe -show_chapters.
type ProbeChapter struct {
	ID        int    `json:"id"`
	TimeBase  string `json:"time_base"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	Tags      struct {
		Title string `json:"title"`
	} `json:"tags"`
}

type probeChaptersOutput struct {
	Chapters []ProbeChapter `json:"chapters"`
}

// AudioStream holds the codec parameters of a single audio stream.
type AudioStream struct {
	CodecName  string
	SampleRate string
	Channels   int
}

type probeStreamsOutput struct {
	Streams []struct {
		CodecType  string `json:"codec_type"`
		CodecName  string `json:"codec_name"`
		SampleRate string `json:"sample_rate"`
		Channels   int    `json:"channels"`
	} `json:"streams"`
}

// probeChapters runs ffprobe -show_chapters on path and returns the result.
func probeChapters(path string) ([]ProbeChapter, error) {
	out, err := exec.Command(
		"ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_chapters",
		path,
	).Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe -show_chapters %q: %w", path, err)
	}
	var result probeChaptersOutput
	if err := json.Unmarshal(out, &result); err != nil {
		return nil, fmt.Errorf("parse ffprobe chapters output: %w", err)
	}
	return result.Chapters, nil
}

// probeAudioStream returns the codec parameters of the first audio stream in path.
func probeAudioStream(path string) (AudioStream, error) {
	out, err := exec.Command(
		"ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		"-select_streams", "a:0",
		path,
	).Output()
	if err != nil {
		return AudioStream{}, fmt.Errorf("ffprobe -show_streams %q: %w", path, err)
	}
	var result probeStreamsOutput
	if err := json.Unmarshal(out, &result); err != nil {
		return AudioStream{}, fmt.Errorf("parse ffprobe streams output: %w", err)
	}
	if len(result.Streams) == 0 {
		return AudioStream{}, fmt.Errorf("no audio streams found in %q", path)
	}
	s := result.Streams[0]
	return AudioStream{
		CodecName:  s.CodecName,
		SampleRate: s.SampleRate,
		Channels:   s.Channels,
	}, nil
}

// checkCompatibility compares two audio streams and returns human-readable
// incompatibility descriptions. An empty slice means the streams are
// copy-safe to concatenate without re-encoding.
func checkCompatibility(a, b AudioStream) []string {
	var warnings []string
	if a.CodecName != b.CodecName {
		warnings = append(warnings, fmt.Sprintf(
			"codec mismatch: %s vs %s", a.CodecName, b.CodecName))
	}
	if a.SampleRate != b.SampleRate {
		warnings = append(warnings, fmt.Sprintf(
			"sample rate mismatch: %s Hz vs %s Hz", a.SampleRate, b.SampleRate))
	}
	if a.Channels != b.Channels {
		warnings = append(warnings, fmt.Sprintf(
			"channel count mismatch: %d vs %d", a.Channels, b.Channels))
	}
	return warnings
}

// validateAgainstProbe compares JSON-derived leaf chapters against those
// reported by ffprobe, matching by normalised title rather than by index.
//
// brandIntroDurationMs is subtracted from each JSON start offset before
// comparison: JSON offsets are measured from after the brand intro, while
// ffprobe timestamps start at 0.
//
// Returns:
//
//	warnings – real problems: timing divergence > toleranceMs, or a JSON
//	           chapter with no matching ffprobe entry.
//	info     – structural Part markers present in ffprobe but absent from
//	           the JSON leaf list; these are expected and not a problem.
func validateAgainstProbe(
	jsonChapters []Chapter,
	pChapters []ProbeChapter,
	brandIntroDurationMs int64,
	toleranceMs float64,
) (warnings, info []string) {
	// Build a normalised-title → ProbeChapter lookup for the ffprobe set.
	probeByTitle := make(map[string]ProbeChapter, len(pChapters))
	for _, pc := range pChapters {
		probeByTitle[normalise(pc.Tags.Title)] = pc
	}

	// Match each JSON leaf chapter to its ffprobe counterpart by title.
	matched := make(map[string]bool, len(jsonChapters))
	for _, jc := range jsonChapters {
		key := normalise(jc.Title)
		pc, ok := probeByTitle[key]
		if !ok {
			warnings = append(warnings, fmt.Sprintf(
				"chapter %q found in metadata but missing from ffprobe", jc.Title))
			continue
		}
		matched[key] = true

		// Adjust for brand-intro offset before comparing start positions.
		adjustedMs := float64(jc.StartMs - brandIntroDurationMs)
		var pStartSec float64
		fmt.Sscanf(pc.StartTime, "%f", &pStartSec)
		pStartMs := pStartSec * 1000.0

		if math.Abs(adjustedMs-pStartMs) > toleranceMs {
			warnings = append(warnings, fmt.Sprintf(
				"chapter %q start diverges: metadata=%.0fms ffprobe=%.0fms",
				jc.Title, adjustedMs, pStartMs))
		}
	}

	// Any unmatched ffprobe chapter is a structural Part marker.
	for _, pc := range pChapters {
		if !matched[normalise(pc.Tags.Title)] {
			info = append(info, fmt.Sprintf(
				"skipped structural marker %q (not a leaf chapter)", pc.Tags.Title))
		}
	}

	return warnings, info
}
