package podcast

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/htmlindex"
)

const itunesNS = "http://www.itunes.com/dtds/podcast-1.0.dtd"

type ParsedFeed struct {
	Title       string
	Author      string
	Description string
	Link        string
	Language    string
	Category    string
	Explicit    bool
	ImageURL    string
	Episodes    []ParsedEpisode
}

type ParsedEpisode struct {
	GUID            string
	Title           string
	Subtitle        string
	Summary         string
	DescriptionHTML string
	Link            string
	AudioURL        string
	ImageURL        string
	PublishedAt     int64
	Duration        int
	Season          int
	EpisodeNum      int
	EpisodeType     string
	Explicit        bool
	EnclosureType   string
	EnclosureLength int64
}

func xmlCharsetReader(charset string, input io.Reader) (io.Reader, error) {
	c := strings.TrimSpace(strings.ToLower(charset))
	if c == "" || c == "utf-8" || c == "utf8" {
		return input, nil
	}
	enc, err := htmlindex.Get(c)
	if err != nil {
		return input, nil
	}
	return enc.NewDecoder().Reader(input), nil
}

// ParseFeed parses RSS 2.0 (with iTunes/Content/Media namespaces) and Atom podcast feeds.
func ParseFeed(r io.Reader) (*ParsedFeed, error) {
	dec := xml.NewDecoder(r)
	dec.CharsetReader = xmlCharsetReader
	dec.Strict = false

	feed := &ParsedFeed{}
	var stack []xml.StartElement
	var inItem bool
	var inAtom bool
	var cur *ParsedEpisode
	var chanDesc, chanSummary, chanSubtitle string
	var epDesc, epContent, epSummary, epSubtitle string
	var epPubRaw string

	readText := func() string {
		var buf strings.Builder
		depth := 1
		for depth > 0 {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				depth++
			case xml.EndElement:
				depth--
			case xml.CharData:
				buf.Write(t)
			}
		}
		// Pop the element we just consumed the EndElement for.
		if len(stack) > 0 {
			stack = stack[:len(stack)-1]
		}
		return strings.TrimSpace(buf.String())
	}

	parentLocal := func() string {
		if len(stack) < 2 {
			return ""
		}
		return strings.ToLower(stack[len(stack)-2].Name.Local)
	}

	attrVal := func(attrs []xml.Attr, names ...string) string {
		for _, want := range names {
			for _, a := range attrs {
				if strings.EqualFold(a.Name.Local, want) {
					if v := strings.TrimSpace(a.Value); v != "" {
						return v
					}
				}
			}
		}
		return ""
	}

	finalizeEpisode := func() {
		if cur == nil {
			return
		}
		if cur.AudioURL == "" {
			cur = nil
			return
		}
		cur.Title = strings.TrimSpace(html.UnescapeString(cur.Title))
		if cur.Title == "" {
			cur.Title = "未命名单集"
		}
		cur.Subtitle = strings.TrimSpace(StripHTMLToText(epSubtitle))

		rawHTML := epContent
		if strings.TrimSpace(epDesc) != "" && (rawHTML == "" || len(epDesc) > len(rawHTML)) {
			rawHTML = epDesc
		}
		if rawHTML == "" {
			rawHTML = epSummary
		}
		cur.DescriptionHTML = strings.TrimSpace(rawHTML)

		summary := StripHTMLToText(rawHTML)
		if summary == "" {
			summary = StripHTMLToText(epSummary)
		}
		if summary == "" {
			summary = cur.Subtitle
		}
		cur.Summary = summary
		cur.PublishedAt = ParsePubDate(epPubRaw)

		if cur.GUID == "" {
			cur.GUID = cur.AudioURL
		}
		if cur.GUID == "" {
			cur.GUID = cur.Title + "|" + epPubRaw
		}
		feed.Episodes = append(feed.Episodes, *cur)
		cur = nil
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(feed.Episodes) > 0 && isTruncatedXMLError(err) {
				break
			}
			return nil, fmt.Errorf("解析 RSS XML 失败: %w", err)
		}

		switch el := tok.(type) {
		case xml.StartElement:
			stack = append(stack, el)
			local := strings.ToLower(el.Name.Local)
			space := strings.ToLower(el.Name.Space)

			if !inAtom && local == "feed" && len(stack) == 1 {
				inAtom = true
				continue
			}

			if (local == "item" && !inAtom) || (local == "entry" && inAtom) {
				inItem = true
				cur = &ParsedEpisode{}
				epDesc, epContent, epSummary, epSubtitle, epPubRaw = "", "", "", "", ""
				continue
			}

			if !inItem {
				switch {
				case local == "title" && (parentLocal() == "channel" || parentLocal() == "feed"):
					if feed.Title == "" {
						feed.Title = html.UnescapeString(readText())
					}
				case local == "link" && (parentLocal() == "channel" || parentLocal() == "feed"):
					href := attrVal(el.Attr, "href")
					if href != "" {
						rel := strings.ToLower(attrVal(el.Attr, "rel"))
						if feed.Link == "" && (rel == "" || rel == "alternate") {
							feed.Link = href
						}
					} else if txt := readText(); txt != "" && feed.Link == "" {
						feed.Link = txt
					}
				case local == "description" && parentLocal() == "channel":
					chanDesc = readText()
				case local == "subtitle" && (parentLocal() == "channel" || parentLocal() == "feed"):
					chanSubtitle = readText()
				case local == "summary" && isItunesTag(space, "summary"):
					chanSummary = readText()
				case local == "author":
					if isItunesTag(space, "author") || parentLocal() == "channel" {
						if txt := readText(); txt != "" && feed.Author == "" {
							feed.Author = html.UnescapeString(txt)
						}
					}
				case local == "name" && parentLocal() == "author" && inAtom:
					if txt := readText(); txt != "" && feed.Author == "" {
						feed.Author = html.UnescapeString(txt)
					}
				case local == "language":
					if txt := readText(); txt != "" && feed.Language == "" {
						feed.Language = txt
					}
				case local == "category":
					if txt := attrVal(el.Attr, "text", "term"); txt != "" && feed.Category == "" {
						feed.Category = html.UnescapeString(txt)
					}
				case local == "explicit":
					if parseExplicit(readText()) {
						feed.Explicit = true
					}
				case local == "image":
					if href := attrVal(el.Attr, "href"); href != "" {
						if feed.ImageURL == "" || isItunesTag(space, "image") {
							feed.ImageURL = href
						}
					}
				case local == "url" && parentLocal() == "image":
					if txt := readText(); txt != "" && feed.ImageURL == "" {
						feed.ImageURL = txt
					}
				case local == "icon" && inAtom:
					if txt := readText(); txt != "" && feed.ImageURL == "" {
						feed.ImageURL = txt
					}
				}
				continue
			}

			// Inside item/entry
			switch {
			case local == "guid" || (local == "id" && inAtom):
				if txt := readText(); txt != "" {
					cur.GUID = txt
				}
			case local == "title":
				if cur.Title == "" {
					cur.Title = readText()
				}
			case local == "link":
				if href := attrVal(el.Attr, "href"); href != "" {
					rel := strings.ToLower(attrVal(el.Attr, "rel"))
					typ := strings.ToLower(attrVal(el.Attr, "type"))
					if rel == "enclosure" && isAudioMedia(href, typ) && cur.AudioURL == "" {
						cur.AudioURL = href
						cur.EnclosureType = typ
						cur.EnclosureLength, _ = strconv.ParseInt(attrVal(el.Attr, "length"), 10, 64)
					} else if cur.Link == "" && (rel == "" || rel == "alternate") {
						cur.Link = href
					}
				} else if txt := readText(); txt != "" && cur.Link == "" {
					cur.Link = txt
				}
			case local == "enclosure":
				u := attrVal(el.Attr, "url")
				typ := strings.ToLower(attrVal(el.Attr, "type"))
				if u != "" && isAudioMedia(u, typ) && cur.AudioURL == "" {
					cur.AudioURL = u
					cur.EnclosureType = typ
					cur.EnclosureLength, _ = strconv.ParseInt(attrVal(el.Attr, "length"), 10, 64)
				}
			case local == "content" && strings.Contains(space, "search.yahoo.com/mrss"):
				u := attrVal(el.Attr, "url")
				typ := strings.ToLower(attrVal(el.Attr, "type"))
				if u != "" && isAudioMedia(u, typ) && cur.AudioURL == "" {
					cur.AudioURL = u
					cur.EnclosureType = typ
					cur.EnclosureLength, _ = strconv.ParseInt(attrVal(el.Attr, "fileSize", "length"), 10, 64)
				}
			case local == "thumbnail" && strings.Contains(space, "search.yahoo.com/mrss"):
				if u := attrVal(el.Attr, "url"); u != "" && cur.ImageURL == "" {
					cur.ImageURL = u
				}
			case local == "image":
				if href := attrVal(el.Attr, "href"); href != "" {
					cur.ImageURL = href
				}
			case local == "encoded" && strings.Contains(space, "purl.org/rss/1.0/modules/content"):
				epContent = readText()
			case local == "content" && inAtom:
				epContent = readText()
			case local == "description":
				epDesc = readText()
			case local == "summary":
				if isItunesTag(space, "summary") || inAtom {
					epSummary = readText()
				}
			case local == "subtitle":
				epSubtitle = readText()
			case local == "pubdate" || local == "published" || local == "updated" || local == "date":
				if txt := readText(); txt != "" && epPubRaw == "" {
					epPubRaw = txt
				}
			case local == "duration":
				if d := ParseDuration(readText()); d > 0 {
					cur.Duration = d
				}
			case local == "season":
				rawSeason := strings.ReplaceAll(strings.TrimSpace(readText()), ",", "")
				if n, convErr := strconv.Atoi(rawSeason); convErr == nil && n > 0 {
					cur.Season = n
				}
			case local == "episode":
				rawEp := strings.ReplaceAll(strings.TrimSpace(readText()), ",", "")
				if n, convErr := strconv.Atoi(rawEp); convErr == nil && n > 0 {
					cur.EpisodeNum = n
				}
			case local == "episodetype":
				cur.EpisodeType = strings.ToLower(strings.TrimSpace(readText()))
			case local == "explicit":
				cur.Explicit = parseExplicit(readText())
			}

		case xml.EndElement:
			local := strings.ToLower(el.Name.Local)
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if inItem && ((local == "item" && !inAtom) || (local == "entry" && inAtom)) {
				finalizeEpisode()
				inItem = false
			}
		}
	}

	feed.Title = strings.TrimSpace(feed.Title)
	desc := StripHTMLToText(chanDesc)
	if desc == "" {
		desc = StripHTMLToText(chanSummary)
	}
	if desc == "" {
		desc = StripHTMLToText(chanSubtitle)
	}
	feed.Description = desc

	if feed.Title == "" && len(feed.Episodes) == 0 {
		return nil, fmt.Errorf("未识别到有效的播客 RSS 内容")
	}
	if feed.Title == "" {
		feed.Title = "未命名播客"
	}
	return feed, nil
}

func isTruncatedXMLError(err error) bool {
	var synErr *xml.SyntaxError
	if !errors.As(err, &synErr) {
		return false
	}
	return strings.Contains(strings.ToLower(synErr.Msg), "unexpected eof")
}

func isItunesTag(space, _ string) bool {
	return space == "" || strings.Contains(space, "itunes.com") || space == itunesNS
}

func parseExplicit(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "yes", "true", "explicit", "1":
		return true
	default:
		return false
	}
}

func isAudioMedia(rawURL, mimeType string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if strings.HasPrefix(mt, "audio/") || mt == "application/ogg" || mt == "application/x-ogg" {
		return true
	}
	if strings.HasPrefix(mt, "video/") || strings.HasPrefix(mt, "image/") || strings.HasPrefix(mt, "text/") {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	ext := strings.ToLower(path.Ext(u.Path))
	switch ext {
	case ".mp3", ".m4a", ".m4b", ".aac", ".ogg", ".opus", ".wav", ".flac", ".weba":
		return true
	}
	// If MIME type is empty or generic octet-stream and URL exists, accept if not obviously non-audio.
	return mt == "" || mt == "application/octet-stream"
}

// ParseDuration parses iTunes duration strings ("HH:MM:SS", "MM:SS", or seconds) into seconds.
func ParseDuration(raw string) int {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		if len(parts) == 2 {
			m, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			secF, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if err1 == nil && err2 == nil && m >= 0 && secF >= 0 {
				return m*60 + int(secF+0.5)
			}
		} else if len(parts) == 3 {
			h, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			m, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			secF, err3 := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
			if err1 == nil && err2 == nil && err3 == nil && h >= 0 && m >= 0 && secF >= 0 {
				return h*3600 + m*60 + int(secF+0.5)
			}
		}
		return 0
	}
	if secF, err := strconv.ParseFloat(s, 64); err == nil && secF > 0 {
		return int(secF + 0.5)
	}
	return 0
}

var pubDateLayouts = []string{
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	time.RFC3339,
	time.RFC3339Nano,
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700",
	"2 Jan 2006 15:04:05 MST",
	"Mon, 02 Jan 2006 15:04:05 +0000",
	"2006-01-02 15:04:05 -0700",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02",
}

// ParsePubDate parses common RSS/Atom date strings into Unix seconds.
func ParsePubDate(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	for _, layout := range pubDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Unix()
		}
	}
	return 0
}

var (
	reScriptStyle = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reBlockBreaks = regexp.MustCompile(`(?i)</?(p|div|br|li|tr|h[1-6]|blockquote)[^>]*>`)
	reAnyTag      = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace  = regexp.MustCompile(`[ \t\r\f]+`)
	reMultiNL     = regexp.MustCompile(`\n{3,}`)
)

// StripHTMLToText converts HTML show notes into readable plain text without unsafe tags.
func StripHTMLToText(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = reScriptStyle.ReplaceAllString(s, " ")
	s = reBlockBreaks.ReplaceAllString(s, "\n")
	s = reAnyTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)

	lines := strings.Split(s, "\n")
	var buf bytes.Buffer
	for _, line := range lines {
		clean := strings.TrimSpace(reMultiSpace.ReplaceAllString(line, " "))
		if clean == "" {
			if buf.Len() > 0 && !strings.HasSuffix(buf.String(), "\n\n") {
				buf.WriteByte('\n')
			}
			continue
		}
		if buf.Len() > 0 && !strings.HasSuffix(buf.String(), "\n") {
			buf.WriteByte('\n')
		}
		buf.WriteString(clean)
		buf.WriteByte('\n')
	}
	out := strings.TrimSpace(reMultiNL.ReplaceAllString(buf.String(), "\n\n"))
	return out
}
