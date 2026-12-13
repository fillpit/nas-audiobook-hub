package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

const maxPromptTranscriptRunes = 120000

type summaryResult struct {
	Overview  string
	KeyPoints []string
	Chapters  []db.AIChapter
}

type flexSeconds float64

func (f *flexSeconds) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = 0
		return nil
	}
	var num float64
	if err := json.Unmarshal(data, &num); err == nil {
		*f = flexSeconds(num)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		parsed, ok := parseFlexibleTimeString(s)
		if ok {
			*f = flexSeconds(parsed)
			return nil
		}
		return fmt.Errorf("invalid timestamp string %q", s)
	}
	return fmt.Errorf("invalid seconds value: %s", trimmed)
}

func parseFlexibleTimeString(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v, true
	}
	parts := strings.Split(s, ":")
	if len(parts) == 2 {
		m, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		sec, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 == nil && err2 == nil {
			return m*60 + sec, true
		}
	} else if len(parts) == 3 {
		h, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		m, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		sec, err3 := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		if err1 == nil && err2 == nil && err3 == nil {
			return h*3600 + m*60 + sec, true
		}
	}
	return 0, false
}

type llmSummaryPayload struct {
	Overview  string   `json:"overview"`
	KeyPoints []string `json:"keyPoints"`
	Chapters  []struct {
		Title    string      `json:"title"`
		StartSec flexSeconds `json:"startSec"`
		EndSec   flexSeconds `json:"endSec"`
		Summary  string      `json:"summary"`
	} `json:"chapters"`
}

func resolveLLMChatURL(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if b == "" {
		b = config.DefaultOpenAIBaseURL
	}
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

func summarizeTranscript(
	ctx context.Context,
	client *http.Client,
	st config.AISettings,
	ep *db.PodcastEpisode,
	podTitle string,
	segments []db.TranscriptSegment,
	plainText string,
	speakerNames map[string]string,
	durationSec float64,
) (*summaryResult, error) {
	compact := buildCompactTranscript(segments, plainText, speakerNames, maxPromptTranscriptRunes)
	if strings.TrimSpace(compact) == "" {
		return nil, fmt.Errorf("逐字稿内容为空，无法生成章节摘要")
	}

	if durationSec <= 0 && ep != nil && ep.Duration > 0 {
		durationSec = float64(ep.Duration)
	}
	if durationSec <= 0 && len(segments) > 0 {
		durationSec = segments[len(segments)-1].EndSec
	}

	langInstruction := "请使用简体中文撰写所有输出字段内容。"
	switch strings.ToLower(strings.TrimSpace(st.SummaryLanguage)) {
	case "en", "en-us":
		langInstruction = "Write all output fields in clear English."
	case "auto":
		langInstruction = "请使用与播客主要内容一致的语言撰写所有输出字段（中英文混杂优先用简体中文）。"
	}

	targetChapters := "5~10"
	if durationSec > 0 && durationSec < 900 {
		targetChapters = "3~5"
	} else if durationSec > 4500 {
		targetChapters = "8~12"
	}

	sysPrompt := fmt.Sprintf(`你是一名专业播客内容编辑。请根据带有起始时间戳（如 [01:23] 或 [1:02:03]）的播客逐字稿，提炼核心摘要、关键要点与带精准时间戳的章节大纲。
%s
必须严格只输出合法 JSON 对象，不要包含任何解释性文字或 Markdown 代码块以外的文本，字段 schema 如下：
{
  "overview": "2~4 句高质量节目整体摘要",
  "keyPoints": ["要点1", "要点2", "要点3"],
  "chapters": [
    {
      "title": "简明章节标题",
      "startSec": 0,
      "endSec": 240,
      "summary": "2~3 句该章节的核心观点或对话内容"
    }
  ]
}
约束：
1. chapters 按 startSec 升序排列，划分 %s 个有意义的主题章节；
2. startSec 和 endSec 必须为非负数字（单位：秒），严格对照逐字稿里的 [MM:SS] / [HH:MM:SS] 时间戳；
3. keyPoints 控制在 3~7 条，言简意赅、避免空洞套话。`, langInstruction, targetChapters)

	title := ""
	if ep != nil {
		title = ep.Title
	}
	userPrompt := fmt.Sprintf("节目：%s\n单集标题：%s\n总时长：%.0f 秒\n\n逐字稿：\n%s", podTitle, title, durationSec, compact)

	model := strings.TrimSpace(st.LLMModel)
	if model == "" {
		model = config.DefaultLLMModel
	}
	endpoint := resolveLLMChatURL(st.LLMBaseURL)

	rawContent, err := callChatCompletions(ctx, client, endpoint, st.LLMAPIKey, model, sysPrompt, userPrompt, true)
	if err != nil {
		return nil, err
	}
	return parseLLMSummaryJSON(rawContent, durationSec)
}

func callChatCompletions(
	ctx context.Context,
	client *http.Client,
	endpoint, apiKey, model, sysPrompt, userPrompt string,
	useJSONFormat bool,
) (string, error) {
	bodyObj := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": userPrompt},
		},
		"temperature": 0.2,
	}
	if useJSONFormat {
		bodyObj["response_format"] = map[string]string{"type": "json_object"}
	}

	payload, err := json.Marshal(bodyObj)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	if key := strings.TrimSpace(apiKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求 LLM 接口失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return "", fmt.Errorf("读取 LLM 响应失败: %w", err)
	}
	if resp.StatusCode == http.StatusBadRequest && useJSONFormat {
		return callChatCompletions(ctx, client, endpoint, apiKey, model, sysPrompt, userPrompt, false)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("LLM 接口返回 HTTP %d: %s", resp.StatusCode, truncateErrText(string(respBytes)))
	}

	var chatResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &chatResp); err != nil {
		return "", fmt.Errorf("解析 LLM 响应结构失败: %w", err)
	}
	if len(chatResp.Choices) == 0 || strings.TrimSpace(chatResp.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("LLM 未返回有效文本内容")
	}
	return chatResp.Choices[0].Message.Content, nil
}

func parseLLMSummaryJSON(rawContent string, maxDuration float64) (*summaryResult, error) {
	cleaned := stripMarkdownCodeFence(rawContent)
	var parsed llmSummaryPayload
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		// Fallback: extract substring from first '{' to last '}'.
		startIdx := strings.Index(cleaned, "{")
		endIdx := strings.LastIndex(cleaned, "}")
		if startIdx >= 0 && endIdx > startIdx {
			sub := cleaned[startIdx : endIdx+1]
			if subErr := json.Unmarshal([]byte(sub), &parsed); subErr != nil {
				return nil, fmt.Errorf("解析章节摘要 JSON 失败: %w", err)
			}
		} else {
			return nil, fmt.Errorf("解析章节摘要 JSON 失败: %w", err)
		}
	}

	res := &summaryResult{
		Overview:  strings.TrimSpace(parsed.Overview),
		KeyPoints: make([]string, 0, len(parsed.KeyPoints)),
		Chapters:  make([]db.AIChapter, 0, len(parsed.Chapters)),
	}
	for _, kp := range parsed.KeyPoints {
		if t := strings.TrimSpace(kp); t != "" {
			res.KeyPoints = append(res.KeyPoints, t)
		}
	}

	for _, ch := range parsed.Chapters {
		title := strings.TrimSpace(ch.Title)
		summary := strings.TrimSpace(ch.Summary)
		if title == "" && summary == "" {
			continue
		}
		start := float64(ch.StartSec)
		end := float64(ch.EndSec)
		if start < 0 {
			start = 0
		}
		if maxDuration > 0 && start > maxDuration {
			start = maxDuration
		}
		if end < 0 {
			end = 0
		}
		if maxDuration > 0 && end > maxDuration {
			end = maxDuration
		}
		res.Chapters = append(res.Chapters, db.AIChapter{
			Title:    title,
			StartSec: start,
			EndSec:   end,
			Summary:  summary,
		})
	}

	sort.Slice(res.Chapters, func(i, j int) bool {
		return res.Chapters[i].StartSec < res.Chapters[j].StartSec
	})

	for i := range res.Chapters {
		if res.Chapters[i].EndSec <= res.Chapters[i].StartSec {
			if i+1 < len(res.Chapters) && res.Chapters[i+1].StartSec > res.Chapters[i].StartSec {
				res.Chapters[i].EndSec = res.Chapters[i+1].StartSec
			} else if maxDuration > res.Chapters[i].StartSec {
				res.Chapters[i].EndSec = maxDuration
			}
		}
	}

	return res, nil
}

func stripMarkdownCodeFence(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "```") {
		if nl := strings.Index(t, "\n"); nl >= 0 {
			t = t[nl+1:]
		} else {
			t = strings.TrimPrefix(t, "```json")
			t = strings.TrimPrefix(t, "```")
		}
		if endFence := strings.LastIndex(t, "```"); endFence >= 0 {
			t = t[:endFence]
		}
	}
	return strings.TrimSpace(t)
}

func buildCompactTranscript(
	segments []db.TranscriptSegment,
	plainText string,
	speakerNames map[string]string,
	maxRunes int,
) string {
	var lines []string
	if len(segments) > 0 {
		var curSpeaker string
		var curStart float64
		var curTexts []string
		var curRunes int

		flush := func() {
			if len(curTexts) == 0 {
				return
			}
			body := strings.TrimSpace(strings.Join(curTexts, " "))
			if curSpeaker != "" {
				display := curSpeaker
				if custom, ok := speakerNames[curSpeaker]; ok && strings.TrimSpace(custom) != "" {
					display = strings.TrimSpace(custom)
				}
				lines = append(lines, fmt.Sprintf("[%s] %s: %s", formatTimestamp(curStart), display, body))
			} else {
				lines = append(lines, fmt.Sprintf("[%s] %s", formatTimestamp(curStart), body))
			}
			curTexts = nil
			curRunes = 0
		}

		for _, seg := range segments {
			txt := strings.TrimSpace(seg.Text)
			if txt == "" {
				continue
			}
			spk := strings.TrimSpace(seg.Speaker)
			rLen := len([]rune(txt))
			if len(curTexts) == 0 {
				curSpeaker = spk
				curStart = seg.StartSec
				curTexts = append(curTexts, txt)
				curRunes = rLen
				continue
			}
			if spk == curSpeaker && curRunes+rLen < 550 {
				curTexts = append(curTexts, txt)
				curRunes += rLen + 1
			} else {
				flush()
				curSpeaker = spk
				curStart = seg.StartSec
				curTexts = append(curTexts, txt)
				curRunes = rLen
			}
		}
		flush()
	} else if strings.TrimSpace(plainText) != "" {
		lines = strings.Split(strings.TrimSpace(plainText), "\n")
	}

	if len(lines) == 0 {
		return ""
	}
	joined := strings.Join(lines, "\n")
	if maxRunes <= 0 || len([]rune(joined)) <= maxRunes {
		return joined
	}

	// Uniform timeline sampling while keeping first and last lines.
	var sampled []string
	totalLines := len(lines)
	step := float64(totalLines) / float64(maxInt(10, totalLines/2))
	if step < 1.2 {
		step = 1.5
	}
	for {
		sampled = sampled[:0]
		var accRunes int
		lastIdx := -1
		for pos := 0.0; int(pos) < totalLines; pos += step {
			idx := int(pos)
			if idx == lastIdx {
				continue
			}
			lastIdx = idx
			sampled = append(sampled, lines[idx])
			accRunes += len([]rune(lines[idx])) + 1
		}
		if lastIdx != totalLines-1 {
			sampled = append(sampled, lines[totalLines-1])
			accRunes += len([]rune(lines[totalLines-1])) + 1
		}
		if accRunes <= maxRunes || step >= float64(totalLines) {
			break
		}
		step *= 1.35
	}
	return strings.Join(sampled, "\n")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
