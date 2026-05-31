package main

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/agnivade/levenshtein"
)

// wordToNum maps English number words (lower-case) to their integer values.
// Covers units, teens, and tens; compounds like "twenty-one" are handled
// by parseSpelledNumber.
var wordToNum = map[string]int{
	"zero":      0,
	"one":       1,
	"two":       2,
	"three":     3,
	"four":      4,
	"five":      5,
	"six":       6,
	"seven":     7,
	"eight":     8,
	"nine":      9,
	"ten":       10,
	"eleven":    11,
	"twelve":    12,
	"thirteen":  13,
	"fourteen":  14,
	"fifteen":   15,
	"sixteen":   16,
	"seventeen": 17,
	"eighteen":  18,
	"nineteen":  19,
	"twenty":    20,
	"thirty":    30,
	"forty":     40,
	"fifty":     50,
	"sixty":     60,
	"seventy":   70,
	"eighty":    80,
	"ninety":    90,
}

// normalise lower-cases s, strips a leading "chapter" prefix, removes all
// runes that are neither alphanumeric, a hyphen, nor whitespace, then
// collapses internal whitespace.
func normalise(s string) string {
	s = strings.ToLower(s)
	// Strip leading "chapter" prefix plus any trailing space/hyphen separator.
	if after, ok := strings.CutPrefix(s, "chapter"); ok {
		s = strings.TrimLeft(after, " -\t")
	}
	// Keep letters, digits, hyphens; map everything else to space.
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// parseSpelledNumber attempts to parse an English-word number such as
// "one", "twenty-one", or "sixty-eight". Returns (value, true) on success.
func parseSpelledNumber(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if n, ok := wordToNum[s]; ok {
		return n, true
	}
	// Try hyphenated compound tens+units: "twenty-one".
	parts := strings.SplitN(s, "-", 2)
	if len(parts) == 2 {
		tens, ok1 := wordToNum[parts[0]]
		ones, ok2 := wordToNum[parts[1]]
		if ok1 && ok2 && tens >= 20 && ones >= 1 && ones <= 9 {
			return tens + ones, true
		}
	}
	return 0, false
}

// toCanonicalNum converts a normalised string to an integer if it represents
// a number, either as plain digits ("1") or English words ("twenty-one").
func toCanonicalNum(s string) (int, bool) {
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	return parseSpelledNumber(s)
}

// similarity returns Levenshtein-based similarity in [0, 1].
// Two identical strings → 1.0; completely different → approaches 0.
func similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	maxLen := len(ra)
	if lb := len(rb); lb > maxLen {
		maxLen = lb
	}
	if maxLen == 0 {
		return 1.0
	}
	dist := levenshtein.ComputeDistance(a, b)
	return 1.0 - float64(dist)/float64(maxLen)
}

// MatchResult describes the outcome of matching a CSV cell against a chapter list.
type MatchResult struct {
	Chapter Chapter
	Score   float64
	// Exact is true when the match was numeric/exact-string (score is always 1.0).
	Exact bool
	// LowConf is true when score < threshold (fuzzy match below the confidence bar).
	LowConf bool
}

// matchChapter finds the best chapter in chapters for the given csvCell.
//
// Strategy:
//  1. Numeric: if csvCell normalises to an integer, find the chapter whose
//     normalised title also resolves to that integer.
//  2. Exact string: normalised titles must be equal.
//  3. Fuzzy: highest Levenshtein similarity; LowConf when < threshold.
//
// Returns (result, true) on success, or (zero, false) if chapters is empty.
func matchChapter(csvCell string, chapters []Chapter, threshold float64) (MatchResult, bool) {
	if len(chapters) == 0 {
		return MatchResult{}, false
	}

	norm := normalise(csvCell)
	cellNum, isNum := toCanonicalNum(norm)

	// 1. Numeric match.
	if isNum {
		for _, ch := range chapters {
			cn := normalise(ch.Title)
			if n, ok := toCanonicalNum(cn); ok && n == cellNum {
				return MatchResult{Chapter: ch, Score: 1.0, Exact: true}, true
			}
		}
	}

	// 2. Exact normalised-string match.
	for _, ch := range chapters {
		if normalise(ch.Title) == norm {
			return MatchResult{Chapter: ch, Score: 1.0, Exact: true}, true
		}
	}

	// 3. Fuzzy fallback.
	best := MatchResult{Score: -1}
	for _, ch := range chapters {
		s := similarity(norm, normalise(ch.Title))
		if s > best.Score {
			best = MatchResult{
				Chapter: ch,
				Score:   s,
				Exact:   false,
			}
		}
	}
	if best.Score < 0 {
		return MatchResult{}, false
	}
	best.LowConf = best.Score < threshold
	return best, true
}
