package podcast

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"

	"nas-audiobook-hub/internal/db"
)

type OPMLOutline struct {
	Title   string `json:"title"`
	FeedURL string `json:"feedUrl"`
	SiteURL string `json:"siteUrl"`
}

type opmlDoc struct {
	XMLName xml.Name        `xml:"opml"`
	Version string          `xml:"version,attr"`
	Head    opmlHead        `xml:"head"`
	Body    opmlBody        `xml:"body"`
}

type opmlHead struct {
	Title       string `xml:"title,omitempty"`
	DateCreated string `xml:"dateCreated,omitempty"`
}

type opmlBody struct {
	Outlines []opmlOutlineXML `xml:"outline"`
}

type opmlOutlineXML struct {
	Text     string           `xml:"text,attr,omitempty"`
	Title    string           `xml:"title,attr,omitempty"`
	Type     string           `xml:"type,attr,omitempty"`
	XMLURL   string           `xml:"xmlUrl,attr,omitempty"`
	HTMLURL  string           `xml:"htmlUrl,attr,omitempty"`
	Outlines []opmlOutlineXML `xml:"outline,omitempty"`
}

// ParseOPML extracts deduplicated podcast feed outlines from an OPML XML stream.
func ParseOPML(r io.Reader) ([]OPMLOutline, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 8*1024*1024))
	if err != nil {
		return nil, err
	}
	var doc opmlDoc
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.CharsetReader = xmlCharsetReader
	dec.Strict = false
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("解析 OPML 失败: %w", err)
	}

	seen := make(map[string]bool)
	var out []OPMLOutline
	var walk func(items []opmlOutlineXML)
	walk = func(items []opmlOutlineXML) {
		for _, item := range items {
			feedURL := strings.TrimSpace(item.XMLURL)
			if feedURL != "" && !seen[feedURL] {
				seen[feedURL] = true
				title := strings.TrimSpace(item.Title)
				if title == "" {
					title = strings.TrimSpace(item.Text)
				}
				out = append(out, OPMLOutline{
					Title:   title,
					FeedURL: feedURL,
					SiteURL: strings.TrimSpace(item.HTMLURL),
				})
			}
			if len(item.Outlines) > 0 {
				walk(item.Outlines)
			}
		}
	}
	walk(doc.Body.Outlines)
	return out, nil
}

// BuildOPML serializes subscribed podcasts into a standard UTF-8 OPML 2.0 document.
func BuildOPML(podcasts []db.Podcast) ([]byte, error) {
	outlines := make([]opmlOutlineXML, 0, len(podcasts))
	for _, p := range podcasts {
		title := strings.TrimSpace(p.Title)
		if title == "" {
			title = p.FeedURL
		}
		outlines = append(outlines, opmlOutlineXML{
			Text:    title,
			Title:   title,
			Type:    "rss",
			XMLURL:  p.FeedURL,
			HTMLURL: p.Link,
		})
	}
	doc := opmlDoc{
		Version: "2.0",
		Head: opmlHead{
			Title:       "StoryHub 播客订阅导出",
			DateCreated: time.Now().UTC().Format(time.RFC1123Z),
		},
		Body: opmlBody{Outlines: outlines},
	}
	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), body...), nil
}
