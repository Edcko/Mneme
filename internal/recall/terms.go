package recall

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// accents maps the accented letters of Spanish and the usual Latin alphabets
// to their plain letter. Every entry is one rune in, one rune out, so a
// position in folded text is the same position in the original.
var accents = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ä': 'a', 'ã': 'a', 'å': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'ö': 'o', 'õ': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u',
	'ñ': 'n', 'ç': 'c', 'ý': 'y', 'ÿ': 'y',
}

// foldRune lower-cases r and removes its accent.
func foldRune(r rune) rune {
	// ASCII has no accents, and most text is ASCII: it skips the table.
	if r < utf8.RuneSelf {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}
	r = unicode.ToLower(r)
	if plain, ok := accents[r]; ok {
		return plain
	}
	return r
}

// fold lower-cases s and removes accents, keeping the number of characters.
func fold(s string) string {
	return string(foldRunes([]rune(s)))
}

// foldRunes is fold over runes.
func foldRunes(in []rune) []rune {
	out := make([]rune, len(in))
	for i, r := range in {
		out[i] = foldRune(r)
	}
	return out
}

// isWordRune reports whether r belongs inside a word.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// stopWords are function words (articles, prepositions, pronouns, auxiliaries
// and question words) of Spanish and English, without accents because text is
// folded before it is compared with them.
var stopWords = wordSet(`
a al algo algun alguna algunas alguno algunos ante antes aqui asi aun aunque
cada como con contra cual cuales cuando cuanta cuantas cuanto cuantos de del
desde donde e el ella ellas ello ellos en entre era eran eras eres es esa esas
ese eso esos esta estaba estaban estado estamos estan estar estas este esto
estos estoy fue fueron fui ha habia han has hay hasta he la las le les lo los
me mi mis mucho muy nada ni no nos nosotros o os otra otro para pero poco por
porque que quien quienes se sea ser si sido sin sobre sois solo somos son soy
su sus tambien tan te tu tus un una uno unos vosotros y ya yo

about after all also am an and any are as at be been being but by can could did
do does for from had has have he her his how i if in into is it its me my not
of on or our she should so than that the their them then there these they this
to us was we were what when where which who whom why will with would you your
`)

func wordSet(list string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(list) {
		set[w] = true
	}
	return set
}

// tokens splits a question into lower-case words, without removing accents
// or stop words.
func tokens(question string) []string {
	return strings.FieldsFunc(strings.ToLower(question), func(r rune) bool {
		return !isWordRune(r)
	})
}

// entityWords returns the words of the question that are not stop words, in
// order and without repeats, accents kept. One-character words stay: `c` and
// `r` are languages.
func entityWords(question string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range tokens(question) {
		if stopWords[fold(w)] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// terms returns what to search for in a question: its words folded, without
// stop words and one-character words, in order, without repeats, at most
// MaxTerms. The result is never nil.
// Searchable reports whether the question holds at least one term, that is,
// whether Recall would not answer it with ErrNoTerms.
func Searchable(question string) bool { return len(terms(question)) > 0 }

func terms(question string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, w := range tokens(question) {
		w = fold(w)
		if len([]rune(w)) < 2 || stopWords[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
		if len(out) == MaxTerms {
			break
		}
	}
	return out
}

// minPrefixLength is the length from which a term is searched as the
// beginning of a word, and the least that a singular form keeps.
const minPrefixLength = 4

// singular returns the singular of a plural term, or "" when the term does
// not look like a plural: `es` goes when at least 4 characters remain,
// otherwise a final `s` (not `ss`) goes when at least 4 remain.
func singular(term string) string {
	n := len([]rune(term))
	switch {
	case strings.HasSuffix(term, "es") && n-2 >= minPrefixLength:
		return strings.TrimSuffix(term, "es")
	case strings.HasSuffix(term, "s") && !strings.HasSuffix(term, "ss") && n-1 >= minPrefixLength:
		return strings.TrimSuffix(term, "s")
	}
	return ""
}

// searchForms derives how the terms are searched: prefixes for terms of 4 or
// more characters, whole words for shorter terms and for singular forms.
// Neither list holds repeats.
func searchForms(terms []string) (prefixes, words []string) {
	seenPrefix, seenWord := map[string]bool{}, map[string]bool{}
	addWord := func(w string) {
		if !seenWord[w] {
			seenWord[w] = true
			words = append(words, w)
		}
	}
	for _, t := range terms {
		if len([]rune(t)) >= minPrefixLength {
			if !seenPrefix[t] {
				seenPrefix[t] = true
				prefixes = append(prefixes, t)
			}
		} else {
			addWord(t)
		}
		if s := singular(t); s != "" {
			addWord(s)
		}
	}
	return prefixes, words
}

// Topic is a topic to look for in texts: its terms, each with the forms a
// question searches a term by.
type Topic struct {
	terms []topicTerm
}

// topicTerm is one term of a topic as it is searched.
type topicTerm struct {
	prefixes, words []string
}

// NewTopic reads the terms of topic the way the terms of a question are read:
// its words without function words and one-character words.
func NewTopic(topic string) Topic {
	var t Topic
	for _, term := range terms(topic) {
		prefixes, words := searchForms([]string{term})
		t.terms = append(t.terms, topicTerm{prefixes: prefixes, words: words})
	}
	return t
}

// Empty reports whether the topic has no terms. No text mentions such a topic.
func (t Topic) Empty() bool { return len(t.terms) == 0 }

// MentionedIn reports whether words, the words of a text as Words returns
// them, hold every term of the topic. A term is found the way a question finds
// it: as the beginning of a word when it has 4 or more characters, as a whole
// word when it is shorter, and by its singular form.
func (t Topic) MentionedIn(words []string) bool {
	if t.Empty() {
		return false
	}
	for _, term := range t.terms {
		if !term.in(words) {
			return false
		}
	}
	return true
}

// in reports whether one of words matches a form of the term.
func (term topicTerm) in(words []string) bool {
	for _, w := range words {
		for _, whole := range term.words {
			if w == whole {
				return true
			}
		}
		for _, prefix := range term.prefixes {
			if strings.HasPrefix(w, prefix) {
				return true
			}
		}
	}
	return false
}

// Words returns the words of text in order, in lower case and without
// accents, which is how the terms of a topic are compared with them.
func Words(text string) []string {
	// Folding keeps every character a letter or not as it was, so the text is
	// folded once and then cut, instead of folding each word apart.
	return strings.FieldsFunc(fold(text), func(r rune) bool {
		return !isWordRune(r)
	})
}
