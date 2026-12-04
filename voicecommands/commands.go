// Package voicecommands applies spoken replacements to recognized text.
package voicecommands

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Command uses the existing voice-commands.json dictionary format.
type Command struct {
	Trigger     string `json:"t"`
	Replacement string `json:"r"`
}

type rule struct {
	Command
	length int
}

// Replacer can be reused across transcripts and goroutines.
type Replacer struct {
	rules []rule
}

// New gives longer phrases precedence and keeps the first of duplicate triggers.
func New(commands []Command) *Replacer {
	r := &Replacer{}
	for _, cmd := range commands {
		cmd.Trigger = strings.TrimSpace(cmd.Trigger)
		if cmd.Trigger != "" {
			r.rules = append(r.rules, rule{Command: cmd, length: len([]rune(cmd.Trigger))})
		}
	}
	slices.SortStableFunc(r.rules, func(a, b rule) int { return b.length - a.length })
	return r
}

var capitalizeNext = regexp.MustCompile(`#M[ \t]*(\p{L})`)

// Replace matches complete phrases case-insensitively. A spoken command takes
// precedence over one adjacent punctuation character on either side. Apply to
// assembled text when a command can span two recognition results.
func (r *Replacer) Replace(text string) string {
	if len(r.rules) == 0 {
		return text
	}
	input := []rune(text)
	var output strings.Builder
	copied := 0
	for pos := 0; pos < len(input); {
		if pos > 0 && wordCharacter(input[pos-1]) {
			pos++
			continue
		}
		end, replacement, ok := r.match(input, pos)
		if !ok {
			pos++
			continue
		}
		left := pos
		for left > copied && horizontalSpace(input[left-1]) {
			left--
		}
		if left > copied && unicode.IsPunct(input[left-1]) {
			left--
		} else {
			left = pos
		}
		right := end
		for right < len(input) && horizontalSpace(input[right]) {
			right++
		}
		if right < len(input) && unicode.IsPunct(input[right]) {
			end = right + 1
		}
		output.WriteString(string(input[copied:left]))
		output.WriteString(replacement)
		copied, pos = end, end
	}
	output.WriteString(string(input[copied:]))
	return capitalizeNext.ReplaceAllStringFunc(output.String(), func(marker string) string {
		return strings.ToUpper(strings.TrimLeft(marker[2:], " \t"))
	})
}

func (r *Replacer) match(input []rune, start int) (int, string, bool) {
	for _, cmd := range r.rules {
		end := start + cmd.length
		if end > len(input) || (end < len(input) && wordCharacter(input[end])) {
			continue
		}
		if strings.EqualFold(string(input[start:end]), cmd.Trigger) {
			return end, cmd.Replacement, true
		}
	}
	return 0, "", false
}

func wordCharacter(ch rune) bool   { return unicode.IsLetter(ch) || unicode.IsNumber(ch) }
func horizontalSpace(ch rune) bool { return ch == ' ' || ch == '\t' }
