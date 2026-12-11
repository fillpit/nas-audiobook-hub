package podcast

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var (
	xiaoyuzhouBaseURL = "https://www.xiaoyuzhoufm.com"
	reNextDataScript  = regexp.MustCompile(`(?is)<script[^>]*id\s*=\s*["']__NEXT_DATA__["'][^>]*>(.*?)</script>`)
)

// IsXiaoyuzhouURL reports whether rawURL points to a Xiaoyuzhou podcast or episode page.
func IsXiaoyuzhouURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(u.Hostname()), "xiaoyuzhoufm.com")
}

type xyzImage struct {
	PicURL string `json:"picUrl"`
}

type xyzPodcast struct {
	PID         string       `json:"pid"`
	Title       string       `json:"title"`
	Author      string       `json:"author"`
	Brief       string       `json:"brief"`
	Description string       `json:"description"`
	Image       xyzImage     `json:"image"`
	Episodes    []xyzEpisode `json:"episodes"`
}

type xyzEpisode struct {
	EID            string     `json:"eid"`
	PID            string     `json:"pid"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	Shownotes      string     `json:"shownotes"`
	PubDate        string     `json:"pubDate"`
	Duration       int        `json:"duration"`
	PayType        string     `json:"payType"`
	IsPrivateMedia bool       `json:"isPrivateMedia"`
	Image          xyzImage   `json:"image"`
	Podcast        *xyzPodcast `json:"podcast"`
	Enclosure      struct {
		URL string `json:"url"`
	} `json:"enclosure"`
	Media struct {
		MimeType string `json:"mimeType"`
		Size     int64  `json:"size"`
		Source   struct {
			URL string `json:"url"`
		} `json:"source"`
	} `json:"media"`
}

type xyzNextData struct {
	Props struct {
		PageProps struct {
			Podcast *xyzPodcast `json:"podcast"`
			Episode *xyzEpisode `json:"episode"`
		} `json:"pageProps"`
	} `json:"props"`
}

func xyzFetchTargetURL(canonicalURL string) string {
	u, err := url.Parse(canonicalURL)
	if err != nil {
		return canonicalURL
	}
	base, err := url.Parse(xiaoyuzhouBaseURL)
	if err != nil || base.Host == "" {
		return canonicalURL
	}
	u.Scheme = base.Scheme
	u.Host = base.Host
	return u.String()
}

// FetchXiaoyuzhouFeed fetches a Xiaoyuzhou podcast or episode page and parses __NEXT_DATA__ into a standard ParsedFeed.
func FetchXiaoyuzhouFeed(ctx context.Context, client *http.Client, canonicalURL string) (string, *ParsedFeed, error) {
	targetURL := xyzFetchTargetURL(canonicalURL)
	pageHTML, _, finalURL, err := fetchURLText(ctx, client, targetURL, browserUserAgentValue)
	if err != nil {
		return "", nil, fmt.Errorf("抓取小宇宙页面失败: %w", err)
	}
	if finalURL == "" {
		finalURL = canonicalURL
	}

	m := reNextDataScript.FindStringSubmatch(pageHTML)
	if len(m) >= 2 {
		var nextData xyzNextData
		if err := json.Unmarshal([]byte(strings.TrimSpace(m[1])), &nextData); err == nil {
			pp := nextData.Props.PageProps
			if pp.Podcast != nil && pp.Podcast.Title != "" {
				return parseXiaoyuzhouPodcastPage(pp.Podcast, canonicalURL)
			}
			if pp.Episode != nil && pp.Episode.Title != "" {
				return parseXiaoyuzhouEpisodePage(ctx, client, pp.Episode, canonicalURL)
			}
		}
	}

	// Fallback to JSON-LD / OpenGraph extraction when __NEXT_DATA__ is absent.
	fallback, _ := parseWebPodcastHTML(pageHTML, canonicalURL, PlatformXiaoyuzhou)
	if fallback != nil && len(fallback.Episodes) > 0 {
		return canonicalURL, fallback, nil
	}

	return "", nil, fmt.Errorf("未在小宇宙页面中解析到节目或单集数据")
}

func parseXiaoyuzhouPodcastPage(pod *xyzPodcast, canonicalURL string) (string, *ParsedFeed, error) {
	resolvedURL := canonicalURL
	if strings.TrimSpace(pod.PID) != "" {
		resolvedURL = "https://www.xiaoyuzhoufm.com/podcast/" + strings.TrimSpace(pod.PID)
	}
	desc := strings.TrimSpace(pod.Description)
	if desc == "" {
		desc = strings.TrimSpace(pod.Brief)
	}
	feed := &ParsedFeed{
		Title:       strings.TrimSpace(pod.Title),
		Author:      strings.TrimSpace(pod.Author),
		Description: desc,
		Link:        resolvedURL,
		Language:    "zh-cn",
		ImageURL:    strings.TrimSpace(pod.Image.PicURL),
		Episodes:    make([]ParsedEpisode, 0, len(pod.Episodes)),
	}
	if feed.Title == "" {
		feed.Title = "小宇宙播客"
	}

	paidCount := 0
	for _, ep := range pod.Episodes {
		parsedEp, isPaid := convertXiaoyuzhouEpisode(&ep, pod.Image.PicURL)
		if parsedEp != nil {
			feed.Episodes = append(feed.Episodes, *parsedEp)
		} else if isPaid {
			paidCount++
		}
	}
	if len(feed.Episodes) == 0 {
		if paidCount > 0 {
			return "", nil, fmt.Errorf("该小宇宙节目的公开单集均为付费/私密内容，暂无可公开订阅的音频")
		}
		return "", nil, fmt.Errorf("该小宇宙节目暂无可用单集")
	}
	return resolvedURL, feed, nil
}

func parseXiaoyuzhouEpisodePage(ctx context.Context, client *http.Client, ep *xyzEpisode, canonicalURL string) (string, *ParsedFeed, error) {
	pod := ep.Podcast
	if pod == nil {
		pod = &xyzPodcast{}
	}
	pid := strings.TrimSpace(ep.PID)
	if pid == "" {
		pid = strings.TrimSpace(pod.PID)
	}

	parsedEp, isPaid := convertXiaoyuzhouEpisode(ep, pod.Image.PicURL)
	if parsedEp == nil {
		if isPaid {
			return "", nil, fmt.Errorf("该小宇宙单集为付费或私密内容，未提供公开音频地址")
		}
		return "", nil, fmt.Errorf("该小宇宙单集未包含有效音频地址")
	}

	// Try fetching the parent podcast page to include the full list of recent public episodes.
	if pid != "" {
		podCanon := "https://www.xiaoyuzhoufm.com/podcast/" + pid
		if podHTML, _, _, err := fetchURLText(ctx, client, xyzFetchTargetURL(podCanon), browserUserAgentValue); err == nil {
			if m := reNextDataScript.FindStringSubmatch(podHTML); len(m) >= 2 {
				var podNext xyzNextData
				if json.Unmarshal([]byte(strings.TrimSpace(m[1])), &podNext) == nil && podNext.Props.PageProps.Podcast != nil {
					if resolvedURL, podFeed, pErr := parseXiaoyuzhouPodcastPage(podNext.Props.PageProps.Podcast, podCanon); pErr == nil {
						found := false
						for _, existing := range podFeed.Episodes {
							if existing.GUID == parsedEp.GUID {
								found = true
								break
							}
						}
						if !found {
							podFeed.Episodes = append([]ParsedEpisode{*parsedEp}, podFeed.Episodes...)
						}
						return resolvedURL, podFeed, nil
					}
				}
			}
		}
	}

	podTitle := strings.TrimSpace(pod.Title)
	if podTitle == "" {
		podTitle = parsedEp.Title
	}
	podDesc := strings.TrimSpace(pod.Description)
	if podDesc == "" {
		podDesc = strings.TrimSpace(pod.Brief)
	}
	podLink := canonicalURL
	if pid != "" {
		podLink = "https://www.xiaoyuzhoufm.com/podcast/" + pid
	}
	podImg := strings.TrimSpace(pod.Image.PicURL)
	if podImg == "" {
		podImg = parsedEp.ImageURL
	}

	return canonicalURL, &ParsedFeed{
		Title:       podTitle,
		Author:      strings.TrimSpace(pod.Author),
		Description: podDesc,
		Link:        podLink,
		Language:    "zh-cn",
		ImageURL:    podImg,
		Episodes:    []ParsedEpisode{*parsedEp},
	}, nil
}

func convertXiaoyuzhouEpisode(ep *xyzEpisode, fallbackCover string) (*ParsedEpisode, bool) {
	if ep == nil {
		return nil, false
	}
	audioURL := strings.TrimSpace(ep.Enclosure.URL)
	if audioURL == "" {
		audioURL = strings.TrimSpace(ep.Media.Source.URL)
	}
	payType := strings.ToUpper(strings.TrimSpace(ep.PayType))
	isPaid := (payType != "" && payType != "FREE") || ep.IsPrivateMedia
	if audioURL == "" {
		return nil, isPaid
	}

	eid := strings.TrimSpace(ep.EID)
	guid := "xyz:" + eid
	epLink := ""
	if eid != "" {
		epLink = "https://www.xiaoyuzhoufm.com/episode/" + eid
	} else {
		guid = audioURL
	}

	shownotesHTML := strings.TrimSpace(ep.Shownotes)
	summary := strings.TrimSpace(ep.Description)
	if summary == "" {
		summary = StripHTMLToText(shownotesHTML)
	}
	if shownotesHTML == "" {
		shownotesHTML = summary
	}

	img := strings.TrimSpace(ep.Image.PicURL)
	if img == "" {
		img = strings.TrimSpace(fallbackCover)
	}
	title := strings.TrimSpace(ep.Title)
	if title == "" {
		title = "未命名单集"
	}

	return &ParsedEpisode{
		GUID:            guid,
		Title:           title,
		Summary:         summary,
		DescriptionHTML: shownotesHTML,
		Link:            epLink,
		AudioURL:        audioURL,
		ImageURL:        img,
		PublishedAt:     ParsePubDate(ep.PubDate),
		Duration:        ep.Duration,
		EnclosureType:   strings.TrimSpace(ep.Media.MimeType),
		EnclosureLength: ep.Media.Size,
	}, false
}
