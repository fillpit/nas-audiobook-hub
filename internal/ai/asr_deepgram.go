package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

type asrResult struct {
	Segments         []db.TranscriptSegment
	PlainText        string
	DetectedLanguage string
	DurationSec      float64
	HasDiarization   bool
	SpeakerCount     int
}

type deepgramResponse struct {
	Metadata struct {
		Duration float64 `json:"duration"`
	} `json:"metadata"`
	Results struct {
		Utterances []struct {
			Start      float64 `json:"start"`
			End        float64 `json:"end"`
			Transcript string  `json:"transcript"`
			Speaker    *int    `json:"speaker"`
		} `json:"utterances"`
		Channels []struct {
			DetectedLanguage string `json:"detected_language"`
			Alternatives     []struct {
				Transcript string `json:"transcript"`
				Paragraphs struct {
					Paragraphs []struct {
						Start     float64 `json:"start"`
						End       float64 `json:"end"`
						Speaker   *int    `json:"speaker"`
						Sentences []struct {
							Text  string  `json:"text"`
							Start float64 `json:"start"`
							End   float64 `json:"end"`
						} `json:"sentences"`
					} `json:"paragraphs"`
				} `json:"paragraphs"`
			} `json:"alternatives"`
		} `json:"channels"`
	} `json:"results"`
}

func transcribeDeepgram(ctx context.Context, client *http.Client, st config.AISettings, chunk audioChunk) (*asrResult, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(st.ASRBaseURL), "/")
	if baseURL == "" {
		baseURL = config.DefaultDeepgramBaseURL
	}
	u, err := url.Parse(baseURL + "/v1/listen")
	if err != nil {
		return nil, fmt.Errorf("Deepgram URL 无效: %w", err)
	}

	model := strings.TrimSpace(st.ASRModel)
	if model == "" {
		model = config.DefaultDeepgramModel
	}
	q := u.Query()
	q.Set("model", model)
	q.Set("smart_format", "true")
	q.Set("punctuate", "true")
	q.Set("paragraphs", "true")
	q.Set("utterances", "true")
	if st.ASRDiarize {
		q.Set("diarize", "true")
	}
	lang := strings.TrimSpace(st.ASRLanguage)
	switch strings.ToLower(lang) {
	case "", "auto":
		q.Set("detect_language", "true")
	case "multi":
		q.Set("language", "multi")
	default:
		q.Set("language", lang)
	}
	u.RawQuery = q.Encode()

	f, err := os.Open(chunk.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), f)
	if err != nil {
		return nil, err
	}
	req.ContentLength = fi.Size()
	if key := strings.TrimSpace(st.ASRAPIKey); key != "" {
		req.Header.Set("Authorization", "Token "+key)
	}
	ct := strings.TrimSpace(chunk.ContentType)
	if ct == "" {
		ct = "audio/mpeg"
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 Deepgram 转写失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("读取 Deepgram 响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Deepgram 返回 HTTP %d: %s", resp.StatusCode, truncateErrText(string(body)))
	}

	var parsed deepgramResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("解析 Deepgram 响应失败: %w", err)
	}

	var rawSegs []rawTranscriptSegment
	var detectedLang string

	// 1. Prefer sentence-level granularity from paragraphs.sentences for crisp bilingual reading.
	if len(parsed.Results.Channels) > 0 {
		ch := parsed.Results.Channels[0]
		detectedLang = strings.TrimSpace(ch.DetectedLanguage)
		if len(ch.Alternatives) > 0 {
			alt := ch.Alternatives[0]
			for _, p := range alt.Paragraphs.Paragraphs {
				spk := ""
				if p.Speaker != nil {
					spk = fmt.Sprintf("%d", *p.Speaker)
				}
				var validSents []struct {
					text  string
					start float64
					end   float64
				}
				totalRunes := 0
				for _, s := range p.Sentences {
					txt := strings.TrimSpace(s.Text)
					if txt == "" {
						continue
					}
					validSents = append(validSents, struct {
						text  string
						start float64
						end   float64
					}{text: txt, start: s.Start, end: s.End})
					totalRunes += len([]rune(txt))
				}
				cursor := p.Start
				pSpan := p.End - p.Start
				for idx, vs := range validSents {
					stSec, enSec := vs.start, vs.end
					if enSec <= stSec && pSpan > 0 && totalRunes > 0 {
						stSec = cursor
						if idx == len(validSents)-1 {
							enSec = p.End
						} else {
							enSec = cursor + pSpan*(float64(len([]rune(vs.text)))/float64(totalRunes))
						}
						cursor = enSec
					}
					rawSegs = append(rawSegs, rawTranscriptSegment{
						StartSec: stSec,
						EndSec:   enSec,
						Speaker:  spk,
						Text:     vs.text,
					})
				}
			}
		}
	}

	// 2. Fallback to utterances if sentence-level paragraphs were not returned.
	if len(rawSegs) == 0 && len(parsed.Results.Utterances) > 0 {
		for _, ut := range parsed.Results.Utterances {
			txt := strings.TrimSpace(ut.Transcript)
			if txt == "" {
				continue
			}
			spk := ""
			if ut.Speaker != nil {
				spk = fmt.Sprintf("%d", *ut.Speaker)
			}
			rawSegs = append(rawSegs, rawTranscriptSegment{
				StartSec: ut.Start,
				EndSec:   ut.End,
				Speaker:  spk,
				Text:     txt,
			})
		}
	}

	// 3. Final fallback to flat transcript text.
	if len(rawSegs) == 0 && len(parsed.Results.Channels) > 0 && len(parsed.Results.Channels[0].Alternatives) > 0 {
		if t := strings.TrimSpace(parsed.Results.Channels[0].Alternatives[0].Transcript); t != "" {
			dur := parsed.Metadata.Duration
			if dur <= 0 {
				dur = chunk.DurationSec
			}
			rawSegs = append(rawSegs, rawTranscriptSegment{
				StartSec: 0,
				EndSec:   dur,
				Text:     t,
			})
		}
	}

	dur := parsed.Metadata.Duration
	if dur <= 0 {
		dur = chunk.DurationSec
	}
	if detectedLang == "" && lang != "" && !strings.EqualFold(lang, "auto") {
		detectedLang = lang
	}

	return finalizeASRResult(rawSegs, detectedLang, dur), nil
}

type rawTranscriptSegment struct {
	StartSec float64
	EndSec   float64
	Speaker  string
	Text     string
}

func finalizeASRResult(rawSegs []rawTranscriptSegment, detectedLang string, durationSec float64) *asrResult {
	rawSegs = splitLongSegmentsToSentences(rawSegs)
	speakerMap := make(map[string]string)
	speakerOrder := 0
	segments := make([]db.TranscriptSegment, 0, len(rawSegs))
	var plainParts []string
	var maxEnd float64

	for _, item := range rawSegs {
		txt := strings.TrimSpace(item.Text)
		if txt == "" {
			continue
		}
		start := item.StartSec
		if start < 0 {
			start = 0
		}
		end := item.EndSec
		if end < start {
			end = start
		}
		if end > maxEnd {
			maxEnd = end
		}

		spkLabel := ""
		rawSpk := strings.TrimSpace(item.Speaker)
		if rawSpk != "" {
			if mapped, ok := speakerMap[rawSpk]; ok {
				spkLabel = mapped
			} else {
				speakerOrder++
				spkLabel = fmt.Sprintf("Speaker %d", speakerOrder)
				speakerMap[rawSpk] = spkLabel
			}
		}

		segID := len(segments) + 1
		segments = append(segments, db.TranscriptSegment{
			ID:       segID,
			StartSec: start,
			EndSec:   end,
			Speaker:  spkLabel,
			Text:     txt,
		})

		if spkLabel != "" {
			plainParts = append(plainParts, fmt.Sprintf("[%s] %s: %s", formatTimestamp(start), spkLabel, txt))
		} else {
			plainParts = append(plainParts, fmt.Sprintf("[%s] %s", formatTimestamp(start), txt))
		}
	}

	if durationSec <= 0 && maxEnd > 0 {
		durationSec = maxEnd
	}

	return &asrResult{
		Segments:         segments,
		PlainText:        strings.Join(plainParts, "\n"),
		DetectedLanguage: detectedLang,
		DurationSec:      durationSec,
		HasDiarization:   speakerOrder > 0,
		SpeakerCount:     speakerOrder,
	}
}

func splitLongSegmentsToSentences(rawSegs []rawTranscriptSegment) []rawTranscriptSegment {
	out := make([]rawTranscriptSegment, 0, len(rawSegs))
	for _, seg := range rawSegs {
		txt := strings.TrimSpace(seg.Text)
		if txt == "" {
			continue
		}
		runeCount := len([]rune(txt))
		wordCount := len(strings.Fields(txt))
		if runeCount <= 110 && wordCount <= 22 {
			out = append(out, seg)
			continue
		}

		sentences := splitSentencesByPunctuation(txt)
		if len(sentences) <= 1 {
			out = append(out, seg)
			continue
		}

		totalRunes := 0
		for _, s := range sentences {
			totalRunes += len([]rune(s))
		}
		if totalRunes <= 0 {
			out = append(out, seg)
			continue
		}

		start := seg.StartSec
		if start < 0 {
			start = 0
		}
		end := seg.EndSec
		if end < start {
			end = start
		}
		span := end - start
		cursor := start

		for i, s := range sentences {
			var nextCursor float64
			if i == len(sentences)-1 {
				nextCursor = end
			} else {
				ratio := float64(len([]rune(s))) / float64(totalRunes)
				nextCursor = cursor + span*ratio
			}
			out = append(out, rawTranscriptSegment{
				StartSec: cursor,
				EndSec:   nextCursor,
				Speaker:  seg.Speaker,
				Text:     s,
			})
			cursor = nextCursor
		}
	}
	return out
}

func splitSentencesByPunctuation(text string) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return nil
	}
	var out []string
	var buf []rune
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		buf = append(buf, r)
		isEndPunct := r == '.' || r == '!' || r == '?' || r == '。' || r == '！' || r == '？'
		if !isEndPunct {
			continue
		}
		// Keep closing quotes/brackets with the sentence.
		for i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\'' || runes[i+1] == '”' || runes[i+1] == '’' || runes[i+1] == ')' || runes[i+1] == '）') {
			i++
			buf = append(buf, runes[i])
		}
		// Avoid splitting decimals or abbreviations like "3.14" or "U.S." when followed immediately by non-space alphanumeric for ASCII '.'.
		if r == '.' && i+1 < len(runes) && runes[i+1] != ' ' && runes[i+1] != '\n' && runes[i+1] != '\t' {
			continue
		}
		// Only split if current sentence has meaningful length (>= 12 runes) and remaining text is non-empty.
		part := strings.TrimSpace(string(buf))
		if len([]rune(part)) >= 12 {
			out = append(out, part)
			buf = buf[:0]
		}
	}
	if rem := strings.TrimSpace(string(buf)); rem != "" {
		if len(out) > 0 && len([]rune(rem)) < 8 {
			out[len(out)-1] = out[len(out)-1] + " " + rem
		} else {
			out = append(out, rem)
		}
	}
	return out
}

func formatTimestamp(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	total := int(sec + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func truncateErrText(s string) string {
	trimmed := strings.TrimSpace(s)
	runes := []rune(trimmed)
	if len(runes) > 300 {
		return string(runes[:300]) + "..."
	}
	return trimmed
}
