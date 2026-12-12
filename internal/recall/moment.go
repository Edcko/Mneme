package recall

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// maxSpan is the longest span ParseMoment reads. It keeps the arithmetic far
// from the limits of a duration.
const maxSpan = 100 * 365 * 24 * time.Hour

// spanUnits are the units of a span, by their letter.
var spanUnits = map[byte]time.Duration{
	'm': time.Minute,
	'h': time.Hour,
	'd': 24 * time.Hour,
	'w': 7 * 24 * time.Hour,
}

// ErrMoment reports text that ParseMoment cannot read.
var ErrMoment = errors.New("recall: not a span such as 2h, a date such as 2026-12-11 or a time such as 2026-12-11T08:30:00-06:00")

// ParseMoment reads a moment the way a person names one:
//
//   - a span, digits followed by m, h, d or w, is that long before now;
//   - a date, YYYY-MM-DD, is a day in the zone of now: its first instant, or
//     its last one when end is true;
//   - a time in RFC 3339 is taken as written.
//
// Space around the text does not count. Anything else is ErrMoment.
func ParseMoment(text string, now time.Time, end bool) (time.Time, error) {
	text = strings.TrimSpace(text)
	if span, ok := parseSpan(text); ok {
		return now.Add(-span), nil
	}
	if day, err := time.ParseInLocation(time.DateOnly, text, now.Location()); err == nil {
		if end {
			return day.AddDate(0, 0, 1).Add(-time.Nanosecond), nil
		}
		return day, nil
	}
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t, nil
	}
	return time.Time{}, ErrMoment
}

// parseSpan reads digits followed by one unit letter.
func parseSpan(text string) (time.Duration, bool) {
	if len(text) < 2 {
		return 0, false
	}
	unit, ok := spanUnits[text[len(text)-1]]
	if !ok {
		return 0, false
	}
	digits := text[:len(text)-1]
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n > int64(maxSpan/unit) {
		return 0, false
	}
	return time.Duration(n) * unit, true
}
