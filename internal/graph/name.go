package graph

import (
	"path"
	"strings"
	"unicode"
)

// CanonicalName returns the key that decides whether two names denote the same
// entity of type t. An empty result means the name cannot identify anything.
//
// File paths keep their case and separators, because both are significant.
// Every other name is lower-cased and reduced to letters, digits, '+' and '#',
// so "React.js" and "ReactJS" match while "C", "C++" and "C#" stay apart.
func CanonicalName(t EntityType, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if t == TypeFile {
		clean := path.Clean(strings.ReplaceAll(name, `\`, "/"))
		if clean == "." || clean == "/" {
			return ""
		}
		return clean
	}
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '#' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
