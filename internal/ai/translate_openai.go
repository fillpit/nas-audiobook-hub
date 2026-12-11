package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"net/http"
)

const (
	translateBatchMaxItems   = 35
	translateBatchMaxRunes   = 3500
	translateContextPrevSize = 2
	translateWorkerCount     = 3
)

type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = 0
		return nil
	}
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		*f = flexInt(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		parsed, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			return fmt.Errorf("invalid segment id string %q", s)
		}
		*f = flexInt(parsed)
		return nil
	}
	return fmt.Errorf("invalid segment id value: %s", trimmed)
}

type translateBatch struct {
	Context []db.TranscriptSegment
	Items   []db.TranscriptSegment
}

type translatePromptItem struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}

type translateResponsePayload struct {
	Translations []struct {
		ID   flexInt `json:"id"`
		Text string  `json:"text"`
	} `json:"translations"`
}

func resolveTargetLanguage(explicit, summaryLang string) string {
	t := strings.TrimSpace(explicit)
	if t == "" || strings.EqualFold(t, "auto") {
		t = strings.TrimSpace(summaryLang)
	}
	if t == "" || strings.EqualFold(t, "auto") {
		return "zh-CN"
	}
	return t
}

func translateSegments(
	ctx context.Context,
	client *http.Client,
	st config.AISettings,
	ep *db.PodcastEpisode,
	podTitle string,
	segments []db.TranscriptSegment,
	targetLang string,
) (map[string]string, error) {
	if len(segments) == 0 {
		return nil, fmt.Errorf("逐字稿为空，无法翻译")
	}

	resolvedLang := resolveTargetLanguage(targetLang, st.SummaryLanguage)
	batches := buildTranslateBatches(segments)
	if len(batches) == 0 {
		return map[string]string{}, nil
	}

	model := strings.TrimSpace(st.LLMModel)
	if model == "" {
		model = config.DefaultLLMModel
	}
	endpoint := resolveLLMChatURL(st.LLMBaseURL)

	langName := "简体中文"
	switch strings.ToLower(resolvedLang) {
	case "en", "en-us":
		langName = "English"
	case "ja", "ja-jp":
		langName = "日本語"
	}

	title := ""
	if ep != nil {
		title = ep.Title
	}
	sysPrompt := fmt.Sprintf(`你是一名专业播客双语字幕译者。请将输入的播客逐字稿短句翻译为自然、口语化、地道流畅的%s。
输入 JSON 包含：
- "context"（可选，仅作语境参考，不要翻译或输出这些条目）
- "items"（需要翻译的条目数组，每条含 "id" 与 "text"）

严格规则：
1. 必须按输入 items 的 "id" 逐条对应输出翻译，不得合并、遗漏或改写 id；
2. 若相邻多条属于同一句英文的断句（如 "Grab a spoon at the store" / "and start on your way home."），请结合上下文翻译得连贯自然，并准确切分回对应 id；
3. 严格只输出合法 JSON 对象，格式如下：
{"translations":[{"id":1,"text":"译文"}]}`, langName)

	type batchResult struct {
		translations map[string]string
		err          error
	}
	results := make([]batchResult, len(batches))
	sem := make(chan struct{}, translateWorkerCount)
	var wg sync.WaitGroup

	for idx, batch := range batches {
		wg.Add(1)
		go func(i int, b translateBatch) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[i] = batchResult{err: ctx.Err()}
				return
			}

			tr, err := translateSingleBatchWithRetry(ctx, client, endpoint, st.LLMAPIKey, model, sysPrompt, podTitle, title, b)
			results[i] = batchResult{translations: tr, err: err}
		}(idx, batch)
	}
	wg.Wait()

	merged := make(map[string]string, len(segments))
	for _, r := range results {
		if r.err != nil {
			return nil, r.err
		}
		for k, v := range r.translations {
			merged[k] = v
		}
	}
	return merged, nil
}

func translateSingleBatchWithRetry(
	ctx context.Context,
	client *http.Client,
	endpoint, apiKey, model, sysPrompt, podTitle, epTitle string,
	batch translateBatch,
) (map[string]string, error) {
	ctxItems := make([]translatePromptItem, 0, len(batch.Context))
	for _, c := range batch.Context {
		ctxItems = append(ctxItems, translatePromptItem{ID: c.ID, Text: c.Text})
	}
	reqItems := make([]translatePromptItem, 0, len(batch.Items))
	for _, it := range batch.Items {
		reqItems = append(reqItems, translatePromptItem{ID: it.ID, Text: it.Text})
	}

	inputObj := map[string]any{
		"podcast": podTitle,
		"episode": epTitle,
		"context": ctxItems,
		"items":   reqItems,
	}
	rawInput, err := json.Marshal(inputObj)
	if err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rawOut, callErr := callChatCompletions(ctx, client, endpoint, apiKey, model, sysPrompt, string(rawInput), true)
		if callErr != nil {
			lastErr = callErr
			continue
		}
		parsed, parseErr := parseTranslateResponseJSON(rawOut)
		if parseErr != nil {
			lastErr = parseErr
			continue
		}
		return parsed, nil
	}
	return nil, lastErr
}

func parseTranslateResponseJSON(rawContent string) (map[string]string, error) {
	cleaned := stripMarkdownCodeFence(rawContent)
	var parsed translateResponsePayload
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		startIdx := strings.Index(cleaned, "{")
		endIdx := strings.LastIndex(cleaned, "}")
		if startIdx >= 0 && endIdx > startIdx {
			if subErr := json.Unmarshal([]byte(cleaned[startIdx:endIdx+1]), &parsed); subErr != nil {
				return nil, fmt.Errorf("解析翻译 JSON 失败: %w", subErr)
			}
		} else {
			return nil, fmt.Errorf("解析翻译 JSON 失败: %w", err)
		}
	}

	out := make(map[string]string, len(parsed.Translations))
	for _, item := range parsed.Translations {
		txt := strings.TrimSpace(item.Text)
		if txt != "" {
			out[strconv.Itoa(int(item.ID))] = txt
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("LLM 未返回有效逐句译文")
	}
	return out, nil
}

func buildTranslateBatches(segments []db.TranscriptSegment) []translateBatch {
	var batches []translateBatch
	var cur []db.TranscriptSegment
	curRunes := 0
	prevTailStart := 0

	flush := func(endIdx int) {
		if len(cur) == 0 {
			return
		}
		var ctxSegs []db.TranscriptSegment
		if prevTailStart > 0 {
			from := prevTailStart - translateContextPrevSize
			if from < 0 {
				from = 0
			}
			ctxSegs = append(ctxSegs, segments[from:prevTailStart]...)
		}
		batches = append(batches, translateBatch{
			Context: ctxSegs,
			Items:   append([]db.TranscriptSegment(nil), cur...),
		})
		cur = nil
		curRunes = 0
		prevTailStart = endIdx
	}

	for i, seg := range segments {
		txt := strings.TrimSpace(seg.Text)
		if txt == "" {
			continue
		}
		rLen := len([]rune(txt))
		if len(cur) > 0 && (len(cur) >= translateBatchMaxItems || curRunes+rLen > translateBatchMaxRunes) {
			flush(i)
		}
		cur = append(cur, seg)
		curRunes += rLen
	}
	flush(len(segments))
	return batches
}
