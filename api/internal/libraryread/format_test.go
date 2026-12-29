package libraryread

import "testing"

func TestFormats(t *testing.T) {
	cues := []Cue{{Start: 0.0004, End: 1.9996, Text: " one\r\n\r\ntwo "}, {Start: 2, End: 3, Text: "  "}, {Start: 3599.9999, End: 3661.5, Text: "a & b"}}
	if got, want := SRT(cues), "1\n00:00:00,000 --> 00:00:02,000\none\ntwo\n\n2\n01:00:00,000 --> 01:01:01,500\na & b\n\n"; got != want {
		t.Errorf("srt %q", got)
	}
	if got, want := VTT(cues), "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\none\ntwo\n\n01:00:00.000 --> 01:01:01.500\na &amp; b\n\n"; got != want {
		t.Errorf("vtt %q", got)
	}
	if got, want := Text(cues), "[00:00:00] one two\n[01:00:00] a & b\n"; got != want {
		t.Errorf("text %q", got)
	}
}
