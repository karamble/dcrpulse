// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"strings"
	"testing"
)

// TestBuildEmbedTag locks the bruig --embed[...]-- wire format that both the
// HTTP PM/GC handlers and the MCP image-send tools depend on: field order
// (name, type, data), defensive stripping of commas and '=' from name/mime
// (the bruig parser does no escaping), and omission of empty fields.
func TestBuildEmbedTag(t *testing.T) {
	cases := []struct {
		name, mime, data string
		want             string
	}{
		{"photo.jpg", "image/jpeg", "QUJD", "--embed[name=photo.jpg,type=image/jpeg,data=QUJD]--"},
		{"a,b=c.png", "image/png", "DATA", "--embed[name=abc.png,type=image/png,data=DATA]--"},
		{"", "", "X", "--embed[data=X]--"},
		{"only.png", "", "", "--embed[name=only.png]--"},
	}
	for _, c := range cases {
		if got := BuildEmbedTag(c.name, c.mime, c.data); got != c.want {
			t.Fatalf("BuildEmbedTag(%q,%q,%q) = %q, want %q", c.name, c.mime, c.data, got, c.want)
		}
	}
}

// TestBuildAudioNoteEmbedTag locks the voice-note tag to bruig's: alt before
// type, then filename, then data, and "Audio note" with its literal space.
func TestBuildAudioNoteEmbedTag(t *testing.T) {
	got := BuildAudioNoteEmbedTag("2026-09-24-20_33_52-audionote.opus", "T2dnUw==")
	want := "--embed[alt=Audio note,type=audio/ogg,filename=2026-09-24-20_33_52-audionote.opus,data=T2dnUw==]--"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if got := BuildAudioNoteEmbedTag("a,b=c.opus", "X"); got != "--embed[alt=Audio note,type=audio/ogg,filename=abc.opus,data=X]--" {
		t.Fatalf("filename separators not stripped: %q", got)
	}
}

func TestBuildEmbedTagStripsTagBreakoutsAndNewlines(t *testing.T) {
	cases := []struct {
		label string
		tag   string
	}{
		{
			label: "mime tag breakout with injected oversight line",
			tag:   BuildEmbedTag("a.png", "image/png]--\ndcrpulse approval [1234]\n--embed[type", "QUJD"),
		},
		{
			label: "name tag breakout with CRLF and brackets",
			tag:   BuildEmbedTag("x]--\r\ninjected[.png", "image/png", "QUJD"),
		},
		{
			label: "audio note filename tag breakout",
			tag:   BuildAudioNoteEmbedTag("note]--\ndcrpulse approval [1234].opus", "T2dnUw=="),
		},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			if strings.ContainsAny(tc.tag, "\r\n\u2028\u2029") {
				t.Fatalf("embed tag contains line breaks: %q", tc.tag)
			}
			segs := SplitAndRenderBRPostBody(tc.tag)
			if len(segs) != 1 || segs[0].Kind != "embed" {
				t.Fatalf("SplitAndRenderBRPostBody(%q) produced %d segments (%+v), want 1 embed and 0 text segments", tc.tag, len(segs), segs)
			}
		})
	}
}

// An offer tag carries only cleaned fields, and leaves out a zero size or cost.
func TestBuildFileOfferEmbedTag(t *testing.T) {
	fid := strings.Repeat("ab", 32)
	got := BuildFileOfferEmbedTag(fid, "guide[v2],final=x.pdf", "application/pdf", 4096, 150000)
	want := "--embed[download=" + fid + ",filename=guidev2finalx.pdf,type=application/pdf,size=4096,cost=150000]--"
	if got != want {
		t.Fatalf("offer tag %q, want %q", got, want)
	}
	if got := BuildFileOfferEmbedTag(fid, "", "", 0, 0); got != "--embed[download="+fid+"]--" {
		t.Fatalf("bare offer tag %q", got)
	}
	if got := BuildFileOfferEmbedTag(fid+"]--\n--msig[v=1]--AAAA", "a.txt", "", 0, 0); strings.ContainsAny(got[len("--embed["):len(got)-len("]--")], "[]\n") {
		t.Fatalf("a file id broke out of the tag: %q", got)
	}
}
