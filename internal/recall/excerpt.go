package recall

import "strings"

// ellipsis marks the end of an excerpt where text was cut.
const ellipsis = "…"

// span is the position of a word in a slice of runes: [start, end).
type span struct{ start, end int }

// excerpt returns the part of content, on one line, that holds the most of
// the search forms: a window of at most ExcerptLength characters that starts
// at a word that matches, the earliest one when several windows tie, cut at
// word boundaries and marked with an ellipsis where text was cut. Without a
// match it is the beginning of the content, and a content that fits is whole.
func excerpt(content string, prefixes, words []string) string {
	text := []rune(strings.Join(strings.Fields(content), " "))
	if len(text) <= ExcerptLength {
		return string(text)
	}
	folded := foldRunes(text)

	var spans []span
	var hits [][]int
	for _, sp := range wordSpans(folded) {
		if forms := matchedForms(string(folded[sp.start:sp.end]), prefixes, words); len(forms) > 0 {
			spans = append(spans, sp)
			hits = append(hits, forms)
		}
	}

	start := 0
	if best := bestWindow(spans, hits, len(prefixes)+len(words)); best >= 0 {
		start = spans[best].start
	}
	end := start + ExcerptLength
	if end >= len(text) {
		end = len(text)
	} else {
		end = cutBefore(text, start, end)
	}

	out := string(text[start:end])
	if start > 0 {
		out = ellipsis + out
	}
	if end < len(text) {
		out += ellipsis
	}
	return out
}

// wordSpans returns the position of every word of text.
func wordSpans(text []rune) []span {
	var out []span
	start := -1
	for i, r := range text {
		switch {
		case isWordRune(r) && start < 0:
			start = i
		case !isWordRune(r) && start >= 0:
			out = append(out, span{start, i})
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, span{start, len(text)})
	}
	return out
}

// matchedForms returns which search forms a folded word matches: the whole
// words come first in numbering, the prefixes follow.
func matchedForms(word string, prefixes, words []string) []int {
	var out []int
	for i, w := range words {
		if word == w {
			out = append(out, i)
		}
	}
	for i, p := range prefixes {
		if strings.HasPrefix(word, p) {
			out = append(out, len(words)+i)
		}
	}
	return out
}

// bestWindow picks, among the windows that start at a matching word, the one
// that holds the most distinct forms; the earliest wins a tie. It returns -1
// when no word matches.
func bestWindow(spans []span, hits [][]int, formCount int) int {
	best, bestCount := -1, 0
	for i := range spans {
		limit := spans[i].start + ExcerptLength
		seen := make([]bool, formCount)
		count := 0
		for j := i; j < len(spans) && spans[j].end <= limit; j++ {
			for _, f := range hits[j] {
				if !seen[f] {
					seen[f] = true
					count++
				}
			}
		}
		if count > bestCount {
			best, bestCount = i, count
		}
	}
	return best
}

// cutBefore moves end back to the nearest space after start, so that no word
// is cut; when the window holds no space it stays where it is. A space at end
// already is a boundary.
func cutBefore(text []rune, start, end int) int {
	if text[end] == ' ' {
		return end
	}
	for i := end - 1; i > start; i-- {
		if text[i] == ' ' {
			return i
		}
	}
	return end
}
