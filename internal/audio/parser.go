package audio

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

type ParsedBookName struct {
	Title    string
	Author   string
	Narrator string
}

type ParsedEpisode struct {
	RawFileName string
	CleanTitle  string
	Section     int // 0=prologue, 1=main, 2=extra
	HasNum      bool
	EpisodeNum  int
	SubOrder    int // -1=none, 0=上, 1=中, 2=下
}

var (
	reInvalidChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	reMultiSpace   = regexp.MustCompile(`\s+`)

	reDirPlatformTag = regexp.MustCompile(`(?i)[\[\(【](?:[^\]\)】]*(?:喜马拉雅|懒人听书|蜻蜓\s*fm|微信|公众号|有声小说|有声书|完整版|完结版|全集|合集|高清|无损|mp3|m4a|flac|aac|128k|320k|www\.|\.com|\.cn|\.net)[^\]\)】]*)[\]\)】]`)
	reURLOrSite      = regexp.MustCompile(`(?i)(?:https?://)?(?:www\.)?[a-z0-9\-]+\.(?:com|cn|net|org|top|vip)`)
	reDirSuffixNoise = regexp.MustCompile(`(?i)(?:[-_\s]*(?:全集|完结版|完整版|有声小说|有声书|mp3|m4a))+$`)

	reDirEpCountBracket = regexp.MustCompile(`[\[\(（【]\s*(?:共|全)?\s*\d{1,5}\s*[回集章讲节话期](?:完|完结)?\s*[\]\)）】]|[\[\(（【]\s*(?:共|全)\s*\d{1,5}\s*[部卷册]?\s*(?:完|完结)?\s*[\]\)）】]`)
	reDirEpCountSuffix  = regexp.MustCompile(`([-_\s]+(?:共|全)?\s*\d{1,5}\s*[回集章讲节话期](?:完|完结)?)($|[-_\s.])`)

	reNarratorParen  = regexp.MustCompile(`[\(（【\[]\s*([^\(（【\[\)）】\]]{1,24}?)\s*(?:演播|播讲|主播|配音|朗读|播音|有声)\s*[\)）】\]]`)
	reNarratorField  = regexp.MustCompile(`(?:演播|播讲|主播|配音|朗读)\s*[:：]\s*([^\s\-_|/\\(\)（）【】\[\]]{1,24})`)
	reNarratorPrefix = regexp.MustCompile(`(?:^|[-_\s]+)(?:演播|播讲|主播|配音|朗读)\s*[:：]?\s*([^\s\-_|/\\(\)（）【】\[\].]{2,20})`)
	reNarratorSuffix = regexp.MustCompile(`[-_\s]+([^\s\-_]{2,16}?)(?:演播|播讲|主播|配音|朗读)$`)
	reTrailingParen  = regexp.MustCompile(`\s*[\(（]\s*([^\(\)（）]{2,8})\s*[\)）]\s*$`)
	reNonPersonParen = regexp.MustCompile(`(?i)(?:季|部|卷|集|回|册|上|中|下|全|完|版|合集|精校|未删减|有声|广播剧|多人|单播|双播|配音|演播|播讲|原著|作者)`)

	reAuthorParen = regexp.MustCompile(`[\(（【\[]\s*([^\(（【\[\)）】\]]{1,24}?)\s*(?:著|原著)\s*[\)）】\]]`)
	reAuthorField = regexp.MustCompile(`(?:作者|原著)\s*[:：]\s*([^\s\-_|/\\(\)（）【】\[\]]{1,24})`)

	reDotReleaseHint = regexp.MustCompile(`(?i)(?:^|\.)(?:(?:19|20)\d{2}|aac|mp3|m4a|m4b|flac|ogg|opus|wma|\d+(?:[~-]\d+)?k(?:bps)?|(?:演播|播讲|主播|配音|朗读)[^.]{1,24})(?:\.|$)`)
	reTechYear       = regexp.MustCompile(`^(?:19|20)\d{2}$`)
	reTechCodec      = regexp.MustCompile(`(?i)^(?:aac|mp3|m4a|m4b|flac|ogg|opus|wma|alac|wav|ape|ac3|dts|mono|stereo|hires|hq|sq)$`)
	reTechBitrate    = regexp.MustCompile(`(?i)^(?:\d+(?:[~-]\d+)?k(?:bps)?|\d+(?:\.\d+)?khz|\d+bit)$`)
	reTechEpCount    = regexp.MustCompile(`^(?:共|全)?\d{1,5}[回集章讲节话期](?:完|完结)?$`)
	reDotNarrPref    = regexp.MustCompile(`^(?:演播|播讲|主播|配音|朗读)[:：\s]*(.+)$`)
	reDotNarrSuff    = regexp.MustCompile(`^(.{2,16}?)(?:演播|播讲|主播|配音|朗读)$`)
	reDotAuthorPref  = regexp.MustCompile(`^(?:作者|原著)[:：\s]*(.+)$`)
	reDotAuthorSuff  = regexp.MustCompile(`^(.{2,16}?)(?:著|原著)$`)
	reShortAsciiTag  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,8}$`)

	reGenericSeasonZH  = regexp.MustCompile(`^第\s*[0-9零〇一二两三四五六七八九十百千万]+\s*[季部卷辑篇册期](?:[\s\-_·|｜:：].*)?$`)
	reGenericSeasonEN  = regexp.MustCompile(`(?i)^(?:season|vol|volume|part|book|cd|disc|disk)\s*0*\d+(?:[\s\-_·|｜:：].*)?$`)
	reGenericSeasonSub = regexp.MustCompile(`^(?:上[部卷册篇]|中[部卷册篇]|下[部卷册篇]|全集|音频|正片|番外)$`)

	reEpWatermark = regexp.MustCompile(`(?i)[\[\(【][^\]\)】]*(?:喜马拉雅|懒人听书|蜻蜓\s*fm|公众号|免费|试听|关注|www\.|\.com|\.cn|\.net|mp3|m4a|320k|128k)[^\]\)】]*[\]\)】]`)

	rePrologue = regexp.MustCompile(`^(?:序章|序幕|序言|楔子|引子|前言|片花|简介|发刊词|导读|开篇)(?:[\s\-_:：.]|$)`)
	reExtra    = regexp.MustCompile(`(?:^|[\s\-_【\[(\(])(?:番外|后记|尾声|彩蛋|附篇|完本感言|感言|预告|花絮)`)

	reZhChapter = regexp.MustCompile(`第\s*([0-9零〇一二两三四五六七八九十百千万]+)\s*[集章回节话卷部期]`)
	rePrefixEng = regexp.MustCompile(`(?i)(?:^|[\s\-_\[])(?:ep|e|ch|chapter|track)\s*0*(\d{1,5})(?:\b|$)`)
	reLeadingN  = regexp.MustCompile(`^\s*(?:[\[\(【]\s*0*(\d{1,5})\s*[\]\)】]|0*(\d{1,5})(?:\s*[\.\-_、:\s]|$))`)
	reAnyNum    = regexp.MustCompile(`0*(\d{1,5})`)

	reSubOrder = regexp.MustCompile(`(?:[\(（\[【\s\-_]|^)([上中下])(?:集|篇|部|卷)?(?:[\)）\]】\s]|$)`)
)

// IsGenericSeasonDirName reports whether name looks like a generic season/part/disc subfolder without a book title.
func IsGenericSeasonDirName(name string) bool {
	s := strings.TrimSpace(FixMojibake(name))
	if s == "" {
		return false
	}
	return reGenericSeasonZH.MatchString(s) || reGenericSeasonEN.MatchString(s) || reGenericSeasonSub.MatchString(s)
}

// ParseBookDirWithParent parses a directory name and falls back to its parent directory when the folder is a generic season/part name.
func ParseBookDirWithParent(dirName, parentDirName string) (ParsedBookName, bool) {
	if !IsGenericSeasonDirName(dirName) {
		return ParseBookDirName(dirName), false
	}
	cleanSub := strings.TrimSpace(FixMojibake(dirName))
	if parent := strings.TrimSpace(FixMojibake(parentDirName)); parent != "" && !IsGenericSeasonDirName(parent) {
		parentParsed := ParseBookDirName(parent)
		if parentParsed.Title != "" {
			parentParsed.Title = strings.TrimSpace(parentParsed.Title + " " + cleanSub)
			return parentParsed, false
		}
	}
	return ParseBookDirName(dirName), true
}

// ParseBookDirName extracts clean book title, author, and narrator from a directory name.
func ParseBookDirName(dirName string) ParsedBookName {
	s := strings.TrimSpace(FixMojibake(dirName))
	s = reURLOrSite.ReplaceAllString(s, " ")
	s = reDirPlatformTag.ReplaceAllString(s, " ")
	s = reDirEpCountBracket.ReplaceAllString(s, " ")

	if strings.Count(s, ".") >= 2 && reDotReleaseHint.MatchString(s) {
		if parsed, ok := parseDotReleaseBookName(s); ok {
			return parsed
		}
	}

	var narrator, author string

	if m := reNarratorParen.FindStringSubmatch(s); len(m) == 2 {
		narrator = strings.TrimSpace(m[1])
		s = strings.Replace(s, m[0], " ", 1)
	} else if m := reNarratorField.FindStringSubmatch(s); len(m) == 2 {
		narrator = strings.TrimSpace(m[1])
		s = strings.Replace(s, m[0], " ", 1)
	}

	if m := reAuthorParen.FindStringSubmatch(s); len(m) == 2 {
		author = strings.TrimSpace(m[1])
		s = strings.Replace(s, m[0], " ", 1)
	} else if m := reAuthorField.FindStringSubmatch(s); len(m) == 2 {
		author = strings.TrimSpace(m[1])
		s = strings.Replace(s, m[0], " ", 1)
	}

	s = reMultiSpace.ReplaceAllString(strings.TrimSpace(s), " ")
	s = reDirEpCountSuffix.ReplaceAllString(s, "$2")
	s = reDirSuffixNoise.ReplaceAllString(s, "")
	s = strings.Trim(s, " -_·|")

	if narrator == "" {
		if m := reNarratorPrefix.FindStringSubmatch(s); len(m) == 2 {
			candNarr := strings.TrimSpace(m[1])
			if candNarr != "" && candNarr != s {
				narrator = candNarr
				s = strings.TrimSpace(strings.Replace(s, m[0], " ", 1))
			}
		}
	}

	if narrator == "" {
		if m := reNarratorSuffix.FindStringSubmatch(s); len(m) == 2 {
			narrator = strings.TrimSpace(m[1])
			s = strings.TrimSpace(strings.TrimSuffix(s, m[0]))
		}
	}

	if narrator == "" {
		if m := reTrailingParen.FindStringSubmatch(s); len(m) == 2 {
			candNarr := strings.TrimSpace(m[1])
			if isLikelyPersonParen(candNarr) {
				narrator = candNarr
				s = strings.TrimSpace(strings.TrimSuffix(s, m[0]))
			}
		}
	}

	// Fallback split "书名 - 演播者" or "书名_演播者" if right side looks like a person/studio name
	if narrator == "" {
		for _, sep := range []string{" - ", "_", "-"} {
			if idx := strings.LastIndex(s, sep); idx > 0 {
				left := strings.TrimSpace(s[:idx])
				right := strings.TrimSpace(s[idx+len(sep):])
				if left != "" && right != "" && runeLen(right) >= 2 && runeLen(right) <= 10 && !containsDigit(right) {
					s = left
					narrator = right
					break
				}
			}
		}
	}

	s = reMultiSpace.ReplaceAllString(strings.TrimSpace(s), " ")
	s = strings.Trim(s, " -_·|")
	if s == "" {
		s = strings.TrimSpace(dirName)
	}
	return ParsedBookName{
		Title:    strings.TrimSpace(s),
		Author:   strings.TrimSpace(author),
		Narrator: strings.TrimSpace(narrator),
	}
}

func parseDotReleaseBookName(s string) (ParsedBookName, bool) {
	parts := strings.Split(s, ".")
	var author, narrator string
	var rest []string
	seenTech := false

	for _, raw := range parts {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		if reTechYear.MatchString(tok) || reTechCodec.MatchString(tok) || reTechBitrate.MatchString(tok) || reTechEpCount.MatchString(tok) {
			seenTech = true
			continue
		}
		if seenTech && reShortAsciiTag.MatchString(tok) {
			continue
		}
		if m := reDotNarrPref.FindStringSubmatch(tok); len(m) == 2 {
			narrator = strings.TrimSpace(m[1])
			continue
		}
		if m := reDotNarrSuff.FindStringSubmatch(tok); len(m) == 2 {
			narrator = strings.TrimSpace(m[1])
			continue
		}
		if m := reDotAuthorPref.FindStringSubmatch(tok); len(m) == 2 {
			author = strings.TrimSpace(m[1])
			continue
		}
		if m := reDotAuthorSuff.FindStringSubmatch(tok); len(m) == 2 {
			author = strings.TrimSpace(m[1])
			continue
		}
		rest = append(rest, tok)
	}

	if len(rest) == 0 {
		return ParsedBookName{}, false
	}
	title := strings.TrimSpace(rest[0])
	if author == "" && len(rest) >= 2 {
		candAuthor := strings.TrimSpace(rest[1])
		if runeLen(candAuthor) >= 2 && runeLen(candAuthor) <= 16 && !containsDigit(candAuthor) {
			author = candAuthor
		}
	}
	if title == "" {
		return ParsedBookName{}, false
	}
	return ParsedBookName{
		Title:    title,
		Author:   strings.TrimSpace(author),
		Narrator: strings.TrimSpace(narrator),
	}, true
}

func isLikelyPersonParen(s string) bool {
	if s == "" || containsDigit(s) || reNonPersonParen.MatchString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r) {
			return false
		}
	}
	l := runeLen(s)
	return l >= 2 && l <= 8
}

// ParseChineseNumber parses Arabic or Chinese numeral strings (e.g. "十二", "一百零五", "123") into an integer.
func ParseChineseNumber(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}

	digitMap := map[rune]int{
		'零': 0, '〇': 0,
		'一': 1, '壹': 1,
		'二': 2, '两': 2, '贰': 2,
		'三': 3, '叁': 3,
		'四': 4, '肆': 4,
		'五': 5, '伍': 5,
		'六': 6, '陆': 6,
		'七': 7, '柒': 7,
		'八': 8, '捌': 8,
		'九': 9, '玖': 9,
	}
	unitMap := map[rune]int{
		'十': 10, '拾': 10,
		'百': 100, '佰': 100,
		'千': 1000, '仟': 1000,
		'万': 10000, '萬': 10000,
	}

	total := 0
	section := 0
	num := 0
	hasDigitOrUnit := false

	for _, r := range s {
		if d, ok := digitMap[r]; ok {
			num = d
			hasDigitOrUnit = true
			continue
		}
		if u, ok := unitMap[r]; ok {
			hasDigitOrUnit = true
			if u == 10000 {
				section = (section + num) * u
				total += section
				section = 0
				num = 0
			} else {
				if num == 0 {
					// Handle leading "十" -> 10, "十二" -> 12
					num = 1
				}
				section += num * u
				num = 0
			}
			continue
		}
		return 0, false
	}
	if !hasDigitOrUnit {
		return 0, false
	}
	return total + section + num, true
}

// ParseEpisodeFileName cleans an episode filename and extracts sorting keys for Chinese audiobooks.
func ParseEpisodeFileName(fileName, bookTitle string) ParsedEpisode {
	base := filepath.Base(fileName)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	name = FixMojibake(name)
	name = reURLOrSite.ReplaceAllString(name, " ")
	name = reEpWatermark.ReplaceAllString(name, " ")
	name = strings.ReplaceAll(name, "－", "-")
	name = reMultiSpace.ReplaceAllString(strings.TrimSpace(name), " ")

	// Strip redundant book title prefix if present (common in Ximalaya/Qingting downloads)
	if bt := strings.TrimSpace(bookTitle); bt != "" && runeLen(bt) >= 2 {
		if strings.HasPrefix(name, bt) {
			rest := strings.TrimSpace(strings.TrimPrefix(name, bt))
			rest = strings.TrimLeft(rest, " -_·|:：")
			if rest != "" {
				name = rest
			}
		}
	}

	pe := ParsedEpisode{
		RawFileName: base,
		CleanTitle:  name,
		Section:     1,
		SubOrder:    -1,
	}

	if rePrologue.MatchString(name) {
		pe.Section = 0
	} else if reExtra.MatchString(name) {
		pe.Section = 2
	}

	// Extract sub-order (上/中/下)
	if m := reSubOrder.FindStringSubmatch(name); len(m) == 2 {
		switch m[1] {
		case "上":
			pe.SubOrder = 0
		case "中":
			pe.SubOrder = 1
		case "下":
			pe.SubOrder = 2
		}
	}

	// Extract episode number in priority order
	if m := reZhChapter.FindStringSubmatch(name); len(m) == 2 {
		if n, ok := ParseChineseNumber(m[1]); ok {
			pe.HasNum = true
			pe.EpisodeNum = n
		}
	}
	if !pe.HasNum {
		if m := rePrefixEng.FindStringSubmatch(name); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil {
				pe.HasNum = true
				pe.EpisodeNum = n
			}
		}
	}
	if !pe.HasNum {
		if m := reLeadingN.FindStringSubmatch(name); len(m) >= 3 {
			numStr := m[1]
			if numStr == "" {
				numStr = m[2]
			}
			if n, err := strconv.Atoi(numStr); err == nil {
				pe.HasNum = true
				pe.EpisodeNum = n
			}
		}
	}
	if !pe.HasNum {
		if m := reAnyNum.FindStringSubmatch(name); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil {
				pe.HasNum = true
				pe.EpisodeNum = n
			}
		}
	}

	// Clean redundant leading track number for display title if there's descriptive text after it
	clean := strings.TrimSpace(name)
	if m := reLeadingN.FindStringIndex(clean); m != nil && m[0] == 0 {
		rest := strings.TrimSpace(clean[m[1]:])
		rest = strings.TrimLeft(rest, "-_·. ")
		if rest != "" {
			clean = rest
		}
	}
	if clean == "" {
		clean = strings.TrimSuffix(base, ext)
	}
	pe.CleanTitle = clean
	return pe
}

// SortEpisodes sorts parsed episodes in natural Chinese audiobook order.
func SortEpisodes(items []ParsedEpisode) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Section != b.Section {
			return a.Section < b.Section
		}
		if a.HasNum != b.HasNum {
			return a.HasNum
		}
		if a.HasNum && a.EpisodeNum != b.EpisodeNum {
			return a.EpisodeNum < b.EpisodeNum
		}
		if a.SubOrder != b.SubOrder {
			return a.SubOrder < b.SubOrder
		}
		if cmp := naturalCompare(a.CleanTitle, b.CleanTitle); cmp != 0 {
			return cmp < 0
		}
		return naturalCompare(a.RawFileName, b.RawFileName) < 0
	})
}

// FormatEpisodeFileName builds a zero-padded clean episode filename, e.g. "001 - 第1集 农场主.m4a".
func FormatEpisodeFileName(index, totalCount int, cleanTitle, ext string) string {
	width := 2
	if totalCount >= 1000 {
		width = 4
	} else if totalCount >= 100 {
		width = 3
	}
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	title := SanitizePathSegment(cleanTitle, fmt.Sprintf("第%d集", index))
	prefix := fmt.Sprintf("%0*d", width, index)
	return fmt.Sprintf("%s - %s%s", prefix, title, ext)
}

// SanitizePathSegment makes an author, title, or filename safe across NAS filesystems.
func SanitizePathSegment(s, fallback string) string {
	s = FixMojibake(strings.TrimSpace(s))
	s = reInvalidChars.ReplaceAllString(s, "_")
	s = strings.Trim(s, ". ")
	s = reMultiSpace.ReplaceAllString(s, " ")
	if s == "" {
		return fallback
	}
	runes := []rune(s)
	if len(runes) > 96 {
		s = strings.TrimSpace(string(runes[:96]))
	}
	if s == "" {
		return fallback
	}
	return s
}

// FixMojibake repairs common Latin-1 mis-decoded GB18030 strings.
func FixMojibake(s string) string {
	if s == "" {
		return ""
	}
	hasHighLatin1 := false
	rawBytes := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xFF {
			return s
		}
		if r >= 0x80 {
			hasHighLatin1 = true
		}
		rawBytes = append(rawBytes, byte(r))
	}
	if !hasHighLatin1 {
		return s
	}
	reader := transform.NewReader(bytes.NewReader(rawBytes), simplifiedchinese.GB18030.NewDecoder())
	decoded, err := io.ReadAll(reader)
	if err != nil || len(decoded) == 0 {
		return s
	}
	out := string(decoded)
	if strings.ContainsRune(out, '\uFFFD') {
		return s
	}
	return out
}

func naturalCompare(a, b string) int {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	ia, ib := 0, 0
	for ia < len(ra) && ib < len(rb) {
		da, db := unicode.IsDigit(ra[ia]), unicode.IsDigit(rb[ib])
		if da && db {
			ja, jb := ia, ib
			for ja < len(ra) && unicode.IsDigit(ra[ja]) {
				ja++
			}
			for jb < len(rb) && unicode.IsDigit(rb[jb]) {
				jb++
			}
			na, _ := strconv.Atoi(string(ra[ia:ja]))
			nb, _ := strconv.Atoi(string(rb[ib:jb]))
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			ia, ib = ja, jb
			continue
		}
		if ra[ia] != rb[ib] {
			if ra[ia] < rb[ib] {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if len(ra) < len(rb) {
		return -1
	}
	if len(ra) > len(rb) {
		return 1
	}
	return 0
}

func runeLen(s string) int {
	return len([]rune(s))
}

func containsDigit(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}
