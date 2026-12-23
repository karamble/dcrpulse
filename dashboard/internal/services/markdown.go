// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

var codeLanguageClass = regexp.MustCompile(`^language-[A-Za-z0-9_+-]+$`)

// Built once at first use; safe for concurrent use.
var (
	mdRendererOnce sync.Once
	mdMD           goldmark.Markdown
	mdPolicy       *bluemonday.Policy
	mdPagePolicy   *bluemonday.Policy
)

func initMDRenderer() {
	mdMD = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(
			html.WithXHTML(),
			html.WithHardWraps(),
		),
	)

	// Deny-by-default policy + explicit allow-list of the tags goldmark
	// emits for the markdown subset our consumers use today. <img> is
	// intentionally NOT allowed to keep the dashboard from silently
	// fetching third-party assets (matches Decrediton's
	// renderProposalImage behaviour for Politeia, and is conservative
	// enough for BR posts in the absence of a better policy).
	mdPolicy = bluemonday.StrictPolicy()
	mdPolicy.AllowStandardURLs()
	// AllowStandardURLs permits relative links, which for posts and comments
	// means a peer can link to any dashboard path and have it open in the
	// current tab (fully-qualified links get target=_blank, relative ones do
	// not). Nothing renders these with an in-app link handler, so absolute
	// http/https/mailto links are the whole of what they need. Pages are the
	// exception and keep relative links; see mdPagePolicy below.
	mdPolicy.AllowRelativeURLs(false)
	mdPolicy.AllowElements(
		"h1", "h2", "h3", "h4", "h5", "h6",
		"p", "br", "hr",
		"strong", "em", "del",
		"code", "pre",
		"blockquote",
		"ul", "ol", "li",
		"table", "thead", "tbody", "tr", "th", "td",
		"a",
	)
	mdPolicy.AllowAttrs("href").OnElements("a")
	// Only goldmark's fence language class; any other class would let the
	// text pick dashboard styles.
	mdPolicy.AllowAttrs("class").Matching(codeLanguageClass).OnElements("code")
	mdPolicy.RequireNoFollowOnLinks(true)
	mdPolicy.AddTargetBlankToFullyQualifiedLinks(true)

	// Pages reuse the same element allow-list as posts, but must keep br://
	// and relative links intact: the Pages viewer intercepts clicks on those
	// to navigate in-app (br://UID/path or a relative page path), while
	// http/https links open externally as usual.
	mdPagePolicy = bluemonday.StrictPolicy()
	mdPagePolicy.AllowElements(
		"h1", "h2", "h3", "h4", "h5", "h6",
		"p", "br", "hr",
		"strong", "em", "del",
		"code", "pre",
		"blockquote",
		"ul", "ol", "li",
		"table", "thead", "tbody", "tr", "th", "td",
		"a",
	)
	mdPagePolicy.AllowAttrs("href").OnElements("a")
	mdPagePolicy.AllowAttrs("class").Matching(codeLanguageClass).OnElements("code")
	mdPagePolicy.AllowURLSchemes("http", "https", "mailto", "br")
	mdPagePolicy.AllowRelativeURLs(true)
	mdPagePolicy.RequireNoFollowOnLinks(true)
	mdPagePolicy.AddTargetBlankToFullyQualifiedLinks(true)
}

// renderPageMarkdownHTML is RenderMarkdownHTML with the page link policy
// (br:// + relative hrefs preserved).
func renderPageMarkdownHTML(src string) string {
	if src == "" {
		return ""
	}
	mdRendererOnce.Do(initMDRenderer)
	var buf bytes.Buffer
	if err := mdMD.Convert([]byte(src), &buf); err != nil {
		settLog.Warnf("page markdown render: %v", err)
		return ""
	}
	return string(mdPagePolicy.SanitizeBytes(buf.Bytes()))
}

// RenderMarkdownHTML converts CommonMark + GFM source to a sanitized
// HTML string. Returns "" if rendering fails; the caller may fall back
// to the raw source in that case. Shared between the Politeia proposal
// renderer and the Bison Relay post-body renderer (both want the same
// strict policy until proven otherwise).
func RenderMarkdownHTML(src string) string {
	if src == "" {
		return ""
	}
	mdRendererOnce.Do(initMDRenderer)
	var buf bytes.Buffer
	if err := mdMD.Convert([]byte(src), &buf); err != nil {
		settLog.Warnf("markdown render: %v", err)
		return ""
	}
	return string(mdPolicy.SanitizeBytes(buf.Bytes()))
}

// BRPostBodySegment is one chunk of a BR post body — either a slab of
// rendered HTML (from a markdown text run) or an inline embed (image
// etc.) whose raw bytes are base64 in DataB64. Mirrors the segment
// shape the dashboard's chat MessageBody already understands client-side.
type BRPostBodySegment struct {
	Kind    string `json:"kind"` // "text" | "embed"
	HTML    string `json:"html,omitempty"`
	Name    string `json:"name,omitempty"`
	Mime    string `json:"mime,omitempty"`
	DataB64 string `json:"data_b64,omitempty"`
	Size    int    `json:"size,omitempty"`
	Alt     string `json:"alt,omitempty"`
	// Download (a 64-hex FID), Cost (in atoms; 1 DCR = 1e8, distinct from the
	// milli-atoms of payment records) and Filename describe a file-transfer
	// embed: --embed[download=<fid>,cost=,filename=,size=,...]--. The bytes are
	// not inline; the viewer fetches them over BR's file-transfer subsystem
	// (paying Cost) rather than from DataB64.
	Download string `json:"download,omitempty"`
	Cost     uint64 `json:"cost,omitempty"`
	Filename string `json:"filename,omitempty"`
	// QuoteFrom/QuotePost describe a quote-by-reference embed
	// (--embed[type=quote,from=<uid>,post=<pid>]--, see
	// docs/features/bison-relay-quote-embed.md). Both are 64-hex or empty.
	// Quote carries the resolved quoted post, filled by the handler.
	QuoteFrom string       `json:"quote_from,omitempty"`
	QuotePost string       `json:"quote_post,omitempty"`
	Quote     *BRQuoteInfo `json:"quote,omitempty"`
}

// BRQuoteInfo is the resolved target of a quote embed. Available is false
// when the quoted post is not in the local store (unsubscribed author).
type BRQuoteInfo struct {
	Available  bool   `json:"available"`
	AuthorNick string `json:"author_nick,omitempty"`
	Title      string `json:"title,omitempty"`
	Snippet    string `json:"snippet,omitempty"`
	// ImageIndex/ImageMime reference the quoted post's first inline image
	// (index in its embed order, servable via the posts embed-data
	// endpoint). Nil when the quoted post has no inline image.
	ImageIndex *int   `json:"image_index,omitempty"`
	ImageMime  string `json:"image_mime,omitempty"`
}

// brQuoteIDRe validates the quote reference ids.
var brQuoteIDRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// brPostEmbedRE matches BR's --embed[k=v,k=v]-- (and the parallel
// --download[...]-- chat-side tag, which we silently drop in posts).
var brPostEmbedRE = regexp.MustCompile(`--(embed|download)\[(.*?)\]--`)

// SplitAndRenderBRPostBody scans a BR post body for --embed[...]-- tags,
// rendering the markdown text between tags through RenderMarkdownHTML
// and emitting each embed as a structured segment so the frontend can
// render images / attachments inline. Download tags (chat-only) are
// skipped since BR doesn't deliver file content via the posts path.
func SplitAndRenderBRPostBody(src string) []BRPostBodySegment {
	if src == "" {
		return nil
	}
	matches := brPostEmbedRE.FindAllStringSubmatchIndex(src, -1)
	if len(matches) == 0 {
		html := RenderMarkdownHTML(src)
		if html == "" {
			return nil
		}
		return []BRPostBodySegment{{Kind: "text", HTML: html}}
	}
	out := make([]BRPostBodySegment, 0, len(matches)*2+1)
	last := 0
	for _, m := range matches {
		if m[0] > last {
			text := src[last:m[0]]
			if html := RenderMarkdownHTML(text); html != "" {
				out = append(out, BRPostBodySegment{Kind: "text", HTML: html})
			}
		}
		kind := src[m[2]:m[3]]
		inner := src[m[4]:m[5]]
		if kind == "embed" {
			out = append(out, parseBREmbedTag(inner))
		}
		// Drop --download[...]-- tags — those are chat-side file transfer
		// chips, not applicable in posts.
		last = m[1]
	}
	if last < len(src) {
		if html := RenderMarkdownHTML(src[last:]); html != "" {
			out = append(out, BRPostBodySegment{Kind: "text", HTML: html})
		}
	}
	return out
}

// BRPageSegment is one chunk of a rendered BR page. Like BRPostBodySegment
// it can be rendered text or an inline embed, but pages add two more kinds:
// "form" (an interactive --form-- block) and section tagging so the viewer
// can patch a single --section id=X-- region when an async form reply lands.
type BRPageSegment struct {
	Kind      string `json:"kind"` // "text" | "embed" | "form"
	SectionID string `json:"section_id,omitempty"`
	// Grid marks segments emitted inside a --grid-- / --/grid-- block so the
	// viewer can lay that contiguous run out in columns instead of stacking.
	// Grid2 is the same idea for --grid2-- / --/grid2-- but a one-per-row blog
	// layout (a wide row per item) rather than a multi-column grid.
	Grid    bool   `json:"grid,omitempty"`
	Grid2   bool   `json:"grid2,omitempty"`
	HTML    string `json:"html,omitempty"`
	Name    string `json:"name,omitempty"`
	Mime    string `json:"mime,omitempty"`
	DataB64 string `json:"data_b64,omitempty"`
	Size    int    `json:"size,omitempty"`
	Alt     string `json:"alt,omitempty"`
	// Download/Cost/Filename describe a file-transfer embed (see
	// BRPostBodySegment): bytes are fetched over BR file transfer, not inline.
	Download string            `json:"download,omitempty"`
	Cost     uint64            `json:"cost,omitempty"`
	Filename string            `json:"filename,omitempty"`
	Fields   []BRPageFormField `json:"fields,omitempty"`
}

// BRPageFormField mirrors bruig's FormField (components/pages/forms.dart):
// fields are parsed from key="value" pairs, with type selecting the control.
// Known types: txtinput, intinput, submit, action, asynctarget, hidden.
type BRPageFormField struct {
	Type      string `json:"type"`
	Name      string `json:"name,omitempty"`
	Label     string `json:"label,omitempty"`
	Hint      string `json:"hint,omitempty"`
	Value     string `json:"value,omitempty"`
	Regexp    string `json:"regexp,omitempty"`
	RegexpStr string `json:"regexpstr,omitempty"`
}

// BRPageFieldCheck is one form value and the pattern its page gave it.
type BRPageFieldCheck struct {
	Pattern string `json:"pattern"`
	Value   string `json:"value"`
}

// CheckBRPageFields reports, per field, whether the value matches its page's
// pattern. The page chooses the pattern, so it is run by Go's regexp, whose
// time is linear in the input. A missing, oversized or uncompilable pattern
// (including JS-only syntax such as lookaround) is no constraint, as is an
// oversized value.
func CheckBRPageFields(fields []BRPageFieldCheck) []bool {
	out := make([]bool, len(fields))
	for i, f := range fields {
		out[i] = true
		if f.Pattern == "" || len(f.Pattern) > 200 || len(f.Value) > 4096 {
			continue
		}
		re, err := regexp.Compile(f.Pattern)
		if err != nil {
			continue
		}
		out[i] = re.MatchString(f.Value)
	}
	return out
}

var (
	// pageSectionStartRE matches bruig's --section id=ID -- start marker
	// (note the trailing " --"); pages emit these on their own line.
	pageSectionStartRE = regexp.MustCompile(`^--section id=(\w+) --$`)
	// pageFormFieldRE matches each key="value" pair on a form field line.
	pageFormFieldRE = regexp.MustCompile(`(\w+)="([^"]*)"`)
)

// SplitAndRenderBRPage turns BR page markdown into structured segments: text
// runs rendered to HTML (br:// + relative links preserved), inline --embed--
// images/attachments, and interactive --form-- blocks. Each segment is tagged
// with the enclosing --section id=X-- (empty when top-level) so the viewer can
// patch one section in place when an async form reply targets it.
func SplitAndRenderBRPage(src string) []BRPageSegment {
	if src == "" {
		return nil
	}
	var out []BRPageSegment
	section := ""
	var textBuf []string
	inForm := false
	inGrid := false
	inGrid2 := false
	var formLines []string

	flushText := func() {
		if len(textBuf) == 0 {
			return
		}
		segs := renderPageTextRun(strings.Join(textBuf, "\n"), section)
		for i := range segs {
			if inGrid {
				segs[i].Grid = true
			}
			if inGrid2 {
				segs[i].Grid2 = true
			}
		}
		out = append(out, segs...)
		textBuf = textBuf[:0]
	}

	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimRight(raw, "\r")
		switch {
		case inForm:
			if line == "--/form--" {
				inForm = false
				out = append(out, parsePageForm(formLines, section))
				formLines = formLines[:0]
				continue
			}
			formLines = append(formLines, line)
		case line == "--form--":
			flushText()
			inForm = true
		case line == "--grid--":
			flushText()
			inGrid = true
		case line == "--/grid--":
			flushText()
			inGrid = false
		case line == "--grid2--":
			flushText()
			inGrid2 = true
		case line == "--/grid2--":
			flushText()
			inGrid2 = false
		case line == "--endofpost--":
			// The intro/main cutoff is meaningful to the blog index (which shows
			// only the text before it); when viewing a full page it is dropped so
			// the marker never renders as literal text and the body still shows.
			continue
		case pageSectionStartRE.MatchString(line):
			flushText()
			section = pageSectionStartRE.FindStringSubmatch(line)[1]
		case line == "--/section--":
			flushText()
			section = ""
		default:
			textBuf = append(textBuf, raw)
		}
	}
	flushText()
	// Tolerate an unterminated form by still emitting what we parsed.
	if inForm && len(formLines) > 0 {
		out = append(out, parsePageForm(formLines, section))
	}
	return out
}

// renderPageTextRun splits a non-form text run by inline --embed-- tags,
// rendering the markdown between them and tagging every segment with section.
func renderPageTextRun(text, section string) []BRPageSegment {
	matches := brPostEmbedRE.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		html := renderPageMarkdownHTML(text)
		if html == "" {
			return nil
		}
		return []BRPageSegment{{Kind: "text", SectionID: section, HTML: html}}
	}
	out := make([]BRPageSegment, 0, len(matches)*2+1)
	last := 0
	for _, m := range matches {
		if m[0] > last {
			if html := renderPageMarkdownHTML(text[last:m[0]]); html != "" {
				out = append(out, BRPageSegment{Kind: "text", SectionID: section, HTML: html})
			}
		}
		if text[m[2]:m[3]] == "embed" {
			emb := parseBREmbedTag(text[m[4]:m[5]])
			out = append(out, BRPageSegment{
				Kind: "embed", SectionID: section,
				Name: emb.Name, Mime: emb.Mime, DataB64: emb.DataB64, Size: emb.Size, Alt: emb.Alt,
				Download: emb.Download, Cost: emb.Cost, Filename: emb.Filename,
			})
		}
		last = m[1]
	}
	if last < len(text) {
		if html := renderPageMarkdownHTML(text[last:]); html != "" {
			out = append(out, BRPageSegment{Kind: "text", SectionID: section, HTML: html})
		}
	}
	return out
}

// parsePageForm builds a form segment from the field lines between --form--
// and --/form--. Mirrors FormBlockSyntax.parse: each line is a set of
// key="value" pairs, with type selecting the control.
func parsePageForm(lines []string, section string) BRPageSegment {
	seg := BRPageSegment{Kind: "form", SectionID: section}
	for _, line := range lines {
		pairs := pageFormFieldRE.FindAllStringSubmatch(line, -1)
		if len(pairs) == 0 {
			continue
		}
		var f BRPageFormField
		for _, p := range pairs {
			switch p[1] {
			case "type":
				f.Type = p[2]
			case "name":
				f.Name = p[2]
			case "label":
				f.Label = p[2]
			case "hint":
				f.Hint = p[2]
			case "value":
				f.Value = p[2]
			case "regexp":
				f.Regexp = p[2]
			case "regexpstr":
				f.RegexpStr = p[2]
			}
		}
		if f.Type == "" {
			continue
		}
		seg.Fields = append(seg.Fields, f)
	}
	return seg
}

// MaxInlineEmbedBytes is the size cap (in decoded bytes) for an inline
// attachment that rides in a PM/GC body via the bruig --embed[...]-- tag.
// Stays comfortably under the 1 MiB floor of BR's per-message payload limit.
const MaxInlineEmbedBytes = 800 * 1024

func cleanEmbedField(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ',', r == '=', r == '[', r == ']',
			r < 0x20, r == 0x7f, r == '\u2028', r == '\u2029':
			return -1
		default:
			return r
		}
	}, s)
}

func cleanEmbedData(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ',', r == '[', r == ']',
			r < 0x20, r == 0x7f, r == '\u2028', r == '\u2029':
			return -1
		default:
			return r
		}
	}, s)
}

// BuildEmbedTag renders bruig's --embed[...]-- tag carrying an inline image.
// Field order mirrors internal/mdembeds so an audited peer parses it
// identically. Bruig does no escaping on name/type/data; commas, '=', brackets,
// and control/line-break runes in name/mime would break or escape the tag
// parser, so they are stripped defensively.
// It is the inverse of parseBREmbedTag and is shared by the HTTP PM/GC handlers
// and the MCP image-send tools so the wire format has a single source of truth.
func BuildEmbedTag(name, mime, dataB64 string) string {
	name = cleanEmbedField(name)
	mime = cleanEmbedField(mime)
	dataB64 = cleanEmbedData(dataB64)
	var parts []string
	if name != "" {
		parts = append(parts, "name="+name)
	}
	if mime != "" {
		parts = append(parts, "type="+mime)
	}
	if dataB64 != "" {
		parts = append(parts, "data="+dataB64)
	}
	return "--embed[" + strings.Join(parts, ",") + "]--"
}

// BuildFileOfferEmbedTag renders the tag that offers a shared file in a chat:
// the message carries the file id and the reader fetches, and pays for, the
// bytes itself. Field order follows the dashboard composer's offer tag.
func BuildFileOfferEmbedTag(fid, filename, mime string, size, cost uint64) string {
	parts := []string{"download=" + cleanEmbedField(fid)}
	if filename = cleanEmbedField(filename); filename != "" {
		parts = append(parts, "filename="+filename)
	}
	if mime = cleanEmbedField(mime); mime != "" {
		parts = append(parts, "type="+mime)
	}
	if size > 0 {
		parts = append(parts, "size="+strconv.FormatUint(size, 10))
	}
	if cost > 0 {
		parts = append(parts, "cost="+strconv.FormatUint(cost, 10))
	}
	return "--embed[" + strings.Join(parts, ",") + "]--"
}

// BuildAudioNoteEmbedTag renders the tag bruig sends for a voice note: alt,
// type, filename, data, with alt written raw exactly as bruig does.
func BuildAudioNoteEmbedTag(filename, dataB64 string) string {
	filename = cleanEmbedField(filename)
	dataB64 = cleanEmbedData(dataB64)
	return "--embed[alt=Audio note,type=audio/ogg,filename=" + filename + ",data=" + dataB64 + "]--"
}

func parseBREmbedTag(inner string) BRPostBodySegment {
	seg := BRPostBodySegment{Kind: "embed"}
	for _, part := range strings.Split(inner, ",") {
		eq := strings.Index(part, "=")
		if eq < 0 {
			continue
		}
		k := part[:eq]
		v := part[eq+1:]
		switch k {
		case "name", "part":
			// A host's ProcessEmbeds re-serializes an embed's name as "part="
			// (mdembeds.EmbeddedArgs.String), so a remotely-fetched embed
			// arrives with part= where the author wrote name=. Accept both.
			seg.Name = v
		case "type":
			seg.Mime = v
		case "data":
			seg.DataB64 = v
		case "size":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				seg.Size = n
			}
		case "alt":
			if dec, err := url.QueryUnescape(v); err == nil {
				seg.Alt = dec
			} else {
				seg.Alt = v
			}
		case "download":
			seg.Download = v
		case "cost":
			if n, err := strconv.ParseUint(v, 10, 64); err == nil {
				seg.Cost = n
			}
		case "filename":
			seg.Filename = v
		case "from":
			if lv := strings.ToLower(v); brQuoteIDRe.MatchString(lv) {
				seg.QuoteFrom = lv
			}
		case "post":
			if lv := strings.ToLower(v); brQuoteIDRe.MatchString(lv) {
				seg.QuotePost = lv
			}
		}
	}
	return seg
}

// BRQuoteFirstImage finds the quoted post's first inline image embed and
// returns its index in the post's embed order (the index the embed-data
// endpoint serves) plus its mime type. Only --embed tags count toward the
// index, matching brclientd's embed indexing; download-only images (paid
// files without inline bytes) are skipped.
func BRQuoteFirstImage(main string) (*int, string) {
	ordinal := 0
	for _, m := range brPostEmbedRE.FindAllStringSubmatch(main, -1) {
		if m[1] != "embed" {
			continue
		}
		seg := parseBREmbedTag(m[2])
		if strings.HasPrefix(seg.Mime, "image/") && seg.DataB64 != "" {
			idx := ordinal
			return &idx, seg.Mime
		}
		ordinal++
	}
	return nil, ""
}

// BRQuoteSnippet reduces a post body to plain text for a quote card:
// embed and download tags are stripped, whitespace is collapsed, and the
// result is bounded. By construction nothing nested is ever resolved.
func BRQuoteSnippet(main string, max int) string {
	text := brPostEmbedRE.ReplaceAllString(main, " ")
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > max {
		cut := text[:max]
		if i := strings.LastIndex(cut, " "); i > max/2 {
			cut = cut[:i]
		} else {
			// No word boundary to cut at: the byte cut may have split a
			// multibyte character, so drop the partial tail.
			cut = strings.ToValidUTF8(cut, "")
		}
		text = cut + "..."
	}
	return text
}
