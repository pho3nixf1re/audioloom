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

// validateAgainstProbe compares JSON-derived chapter boundaries against
// those reported by ffprobe. toleranceMs is the maximum allowed difference
// (in ms) before a warning is emitted. All warnings are non-fatal.
func validateAgainstProbe(jsonChapters []Chapter, pChapters []ProbeChapter, toleranceMs float64) []string {
	var warnings []string

	if len(jsonChapters) != len(pChapters) {
		warnings = append(warnings, fmt.Sprintf(
			"chapter count mismatch: metadata JSON has %d, ffprobe reports %d",
			len(jsonChapters), len(pChapters),
		))
	}

	n := len(jsonChapters)
	if len(pChapters) < n {
		n = len(pChapters)
	}
	for i := 0; i < n; i++ {
		jStartMs := float64(jsonChapters[i].StartMs)

		var pStartSec float64
		fmt.Sscanf(pChapters[i].StartTime, "%f", &pStartSec)
		pStartMs := pStartSec * 1000.0

		if math.Abs(jStartMs-pStartMs) > toleranceMs {
			warnings = append(warnings, fmt.Sprintf(
				"chapter %d %q start diverges: metadata=%dms ffprobe=%.0fms",
				i+1, jsonChapters[i].Title, jsonChapters[i].StartMs, pStartMs,
			))
		}
	}
	return warnings
}
