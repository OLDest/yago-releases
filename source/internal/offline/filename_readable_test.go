package offline

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadableNameEmptyAndPunctuationFallback(t *testing.T) {
	tests := []struct {
		name     string
		expected string
	}{
		{"", "Трек"},
		{".", "Трек"},
		{"...", "Трек"},
		{"   ", "Трек"},
		{" . ", "Трек"},
		{"..", "Трек"},
		{"... ", "Трек"},
		{"  ...  ", "Трек"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readableName(tt.name)
			if got != tt.expected {
				t.Errorf("readableName(%q) = %q; want %q", tt.name, got, tt.expected)
			}
		})
	}
}

func TestReadableNameControlAndForbiddenCharReplacement(t *testing.T) {
	tests := []struct {
		name     string
		expected string
	}{
		{"a\x00b", "a b"},
		{"a<\nb", "a b"},
		{"a>b", "a b"},
		{"a:b", "a b"},
		{"a\"b", "a b"},
		{"a'b", "a'b"},
		{"a|b", "a b"},
		{"a?b", "a b"},
		{"a*b", "a b"},
		{"a/b", "a b"},
		{"a\\b", "a b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readableName(tt.name)
			if got != tt.expected {
				t.Errorf("readableName(%q) = %q; want %q", tt.name, got, tt.expected)
			}
		})
	}
}

func TestReadableNameWhitespaceCollapsingAndTrimming(t *testing.T) {
	tests := []struct {
		name     string
		expected string
	}{
		{"  hello  ", "hello"},
		{"   \t\nworld\t\n  ", "world"},
		{"a  b", "a b"},
		{"a\tb", "a b"},
		{"a\nb", "a b"},
		{"...extra...", "extra"},
		{"   ...extra...   ", "extra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readableName(tt.name)
			if got != tt.expected {
				t.Errorf("readableName(%q) = %q; want %q", tt.name, got, tt.expected)
			}
		})
	}
}

func TestReadableNameReservedWindowsNames(t *testing.T) {
	tests := []struct {
		name     string
		expected string
	}{
		{"CON", "_CON"},
		{"con.txt", "_con.txt"},
		{"Con.TXT", "_Con.TXT"},
		{"AUX", "_AUX"},
		{"NUL", "_NUL"},
		{"COM1", "_COM1"},
		{"com9", "_com9"},
		{"LPT3", "_LPT3"},
		{"lpt9", "_lpt9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readableName(tt.name)
			if got != tt.expected {
				t.Errorf("readableName(%q) = %q; want %q", tt.name, got, tt.expected)
			}
		})
	}
}

func TestReadableNameNormalNamesNoUnderscore(t *testing.T) {
	tests := []struct {
		name     string
		expected string
	}{
		{"Hello World", "Hello World"},
		{"Артист - Название.mp3", "Артист - Название.mp3"},
		{"Трек 123", "Трек 123"},
		{"music.flac", "music.flac"},
		{"song (2024).mp3", "song (2024).mp3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readableName(tt.name)
			if got != tt.expected {
				t.Errorf("readableName(%q) = %q; want %q", tt.name, got, tt.expected)
			}
		})
	}
}

func TestReadableNameLongCyrillicWithin160Bytes(t *testing.T) {
	longTitle := strings.Repeat("А", 150) + " тест"
	got := readableName(longTitle)
	if len(got) > 160 {
		t.Errorf("readableName(%q) length %d exceeds 160 bytes", longTitle, len(got))
	}
	if !utf8.ValidString(got) || got != strings.Repeat("А", 80) {
		t.Errorf("readableName returned invalid or incorrectly truncated Cyrillic text: %q", got)
	}
}
