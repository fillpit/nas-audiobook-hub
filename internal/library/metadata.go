package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"nas-audiobook-hub/internal/db"
)

const metadataFileName = "metadata.json"

type StoryHubMetaExt struct {
	SkipIntroSec int    `json:"skipIntroSec"`
	SkipOutroSec int    `json:"skipOutroSec"`
	ScrapeSource string `json:"scrapeSource,omitempty"`
	ScrapeStatus string `json:"scrapeStatus,omitempty"`
}

// BookMetadataFile follows Audiobookshelf's metadata.json conventions with an optional storyhub extension.
type BookMetadataFile struct {
	Title         string           `json:"title"`
	Subtitle      string           `json:"subtitle,omitempty"`
	Authors       []string         `json:"authors,omitempty"`
	Narrators     []string         `json:"narrators,omitempty"`
	Series        []string         `json:"series,omitempty"`
	Genres        []string         `json:"genres,omitempty"`
	PublishedYear string           `json:"publishedYear,omitempty"`
	Description   string           `json:"description,omitempty"`
	Language      string           `json:"language,omitempty"`
	StoryHub      *StoryHubMetaExt `json:"storyhub,omitempty"`
}

func WriteBookMetadata(bookDir string, book db.Book) error {
	if strings.TrimSpace(bookDir) == "" {
		return fmt.Errorf("empty book dir")
	}
	meta := BookMetadataFile{
		Title:       strings.TrimSpace(book.Title),
		Subtitle:    strings.TrimSpace(book.Subtitle),
		Description: strings.TrimSpace(book.Description),
		Language:    strings.TrimSpace(book.Language),
		StoryHub: &StoryHubMetaExt{
			SkipIntroSec: book.SkipIntroSec,
			SkipOutroSec: book.SkipOutroSec,
			ScrapeSource: book.ScrapeSource,
			ScrapeStatus: book.ScrapeStatus,
		},
	}
	if a := strings.TrimSpace(book.Author); a != "" && a != "未知作者" {
		meta.Authors = []string{a}
	}
	if n := strings.TrimSpace(book.Narrator); n != "" && n != "未知演播者" {
		meta.Narrators = []string{n}
	}
	if s := strings.TrimSpace(book.Series); s != "" {
		if seq := strings.TrimSpace(book.SeriesSeq); seq != "" {
			meta.Series = []string{s + " #" + seq}
		} else {
			meta.Series = []string{s}
		}
	}
	if g := strings.TrimSpace(book.Genre); g != "" {
		meta.Genres = []string{g}
	}
	if book.Year > 0 {
		meta.PublishedYear = strconv.Itoa(book.Year)
	}

	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(bookDir, metadataFileName)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o666); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func ReadBookMetadata(bookDir string) (*BookMetadataFile, error) {
	raw, err := os.ReadFile(filepath.Join(bookDir, metadataFileName))
	if err != nil {
		return nil, err
	}
	var meta BookMetadataFile
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}
