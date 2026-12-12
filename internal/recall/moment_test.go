package recall

import (
	"testing"
	"time"
)

func TestParseMoment(t *testing.T) {
	zone := time.FixedZone("test", -6*60*60)
	now := time.Date(2026, 12, 12, 11, 35, 27, 0, zone)

	tests := []struct {
		name string
		text string
		end  bool
		want time.Time
	}{
		{"minutes ago", "90m", false, now.Add(-90 * time.Minute)},
		{"hours ago", "2h", false, now.Add(-2 * time.Hour)},
		{"days ago", "1d", false, now.Add(-24 * time.Hour)},
		{"weeks ago", "2w", false, now.Add(-14 * 24 * time.Hour)},
		{"no time ago is now", "0m", false, now},
		{"a span is the same moment at either end", "2h", true, now.Add(-2 * time.Hour)},
		{"a date begins at its first instant", "2026-12-11", false, time.Date(2026, 12, 11, 0, 0, 0, 0, zone)},
		{"a date ends at its last instant", "2026-12-11", true, time.Date(2026, 12, 11, 23, 59, 59, 999999999, zone)},
		{"a time is taken as written", "2026-12-11T08:30:00-06:00", false, time.Date(2026, 12, 11, 8, 30, 0, 0, zone)},
		{"a time keeps its own zone", "2026-12-11T14:30:00Z", true, time.Date(2026, 12, 11, 14, 30, 0, 0, time.UTC)},
		{"surrounding space does not count", "  2h ", false, now.Add(-2 * time.Hour)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseMoment(tt.text, now, tt.end)
			if err != nil {
				t.Fatalf("ParseMoment(%q) error = %v", tt.text, err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("ParseMoment(%q) = %s, want %s", tt.text, got, tt.want)
			}
		})
	}
}

func TestParseMomentRejectsWhatItCannotRead(t *testing.T) {
	now := time.Date(2026, 12, 12, 11, 35, 27, 0, time.UTC)

	for _, text := range []string{
		"", "   ", "yesterday", "ayer",
		"2", "h", "2x", "-2h", "+2h", "2.5h", "2h30m", "2 h", "2H",
		"99999999999999999999h", "1234567h",
		"2026-13-01", "2026-12-32", "11-12-2026", "2026-12-11 08:30", "2026-12-11T08:30:00",
	} {
		t.Run(text, func(t *testing.T) {
			if got, err := ParseMoment(text, now, false); err == nil {
				t.Errorf("ParseMoment(%q) = %s, want an error", text, got)
			}
		})
	}
}
