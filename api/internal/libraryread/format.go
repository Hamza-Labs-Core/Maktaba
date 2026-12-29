package libraryread

import (
	"fmt"
	"math"
	"strings"
)

// Clock is sec as HH:MM:SS.mmm, with sep before the milliseconds ("." in WebVTT, "," in SRT).
func Clock(sec float64, sep string) string {
	ms := int64(math.Round(math.Max(sec, 0) * 1000))
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", ms/3600000, ms/60000%60, ms/1000%60, sep, ms%1000)
}

// SRT is the cues as a SubRip file.
func SRT(cues []Cue) string {
	var b strings.Builder
	n := 0
	for _, c := range cues {
		if t := cueText(c.Text); t != "" {
			n++
			fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", n, Clock(c.Start, ","), Clock(c.End, ","), t)
		}
	}
	return b.String()
}

// VTT is the cues as a WebVTT file.
func VTT(cues []Cue) string {
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		if t := cueText(c.Text); t != "" {
			fmt.Fprintf(&b, "%s --> %s\n%s\n\n", Clock(c.Start, "."), Clock(c.End, "."), escape.Replace(t))
		}
	}
	return b.String()
}

// Text is the cues as lines that start with their time.
func Text(cues []Cue) string {
	var b strings.Builder
	for _, c := range cues {
		if t := strings.Join(strings.Fields(c.Text), " "); t != "" {
			fmt.Fprintf(&b, "[%s] %s\n", Clock(c.Start, ".")[:8], t)
		}
	}
	return b.String()
}

// cueText drops the empty lines of a cue: one would end it early.
func cueText(s string) string {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}
