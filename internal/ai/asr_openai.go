package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"nas-audiobook-hub/internal/config"
)

type openAITranscribeResponse struct {
	Language string  `json:"language"`
	Duration float64 `json:"duration"`
	Text     string  `json:"text"`
	Segments []struct {
		Start   float64 `json:"start"`
		End     float64 `json:"end"`
		Text    string  `json:"text"`
		Speaker any     `json:"speaker"`
	} `json:"segments"`
}

func resolveOpenAITranscribeURL(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if b == "" {
		b = config.DefaultOpenAIBaseURL
	}
	if strings.HasSuffix(b, "/audio/transcriptions") {
		return b
	}
	return b + "/audio/transcriptions"
}

func transcribeOpenAI(ctx context.Context, client *http.Client, st config.AISettings, chunks []audioChunk) (*asrResult, error) {
	endpoint := resolveOpenAITranscribeURL(st.ASRBaseURL)
	model := strings.TrimSpace(st.ASRModel)
	if model == "" {
		model = config.DefaultOpenAIASRModel
	}
	lang := strings.TrimSpace(st.ASRLanguage)
	if strings.EqualFold(lang, "auto") || strings.EqualFold(lang, "multi") {
		lang = ""
	}
	preferDiarize := st.ASRDiarize && strings.Contains(strings.ToLower(model), "diarize")

	var allRaw []rawTranscriptSegment
	var totalDur float64
	var detectedLang string

	for _, chunk := range chunks {
		respObj, err := transcribeOpenAIChunkWithFallback(ctx, client, endpoint, st.ASRAPIKey, model, lang, preferDiarize, chunk)
		if err != nil {
			return nil, err
		}
		if detectedLang == "" && strings.TrimSpace(respObj.Language) != "" {
			detectedLang = strings.TrimSpace(respObj.Language)
		}
		chunkDur := respObj.Duration
		if chunkDur <= 0 {
			chunkDur = chunk.DurationSec
		}
		totalDur += chunkDur

		if len(respObj.Segments) > 0 {
			for _, seg := range respObj.Segments {
				txt := strings.TrimSpace(seg.Text)
				if txt == "" {
					continue
				}
				allRaw = append(allRaw, rawTranscriptSegment{
					StartSec: chunk.OffsetSec + seg.Start,
					EndSec:   chunk.OffsetSec + seg.End,
					Speaker:  stringifySpeaker(seg.Speaker),
					Text:     txt,
				})
			}
		} else if t := strings.TrimSpace(respObj.Text); t != "" {
			allRaw = append(allRaw, rawTranscriptSegment{
				StartSec: chunk.OffsetSec,
				EndSec:   chunk.OffsetSec + chunkDur,
				Text:     t,
			})
		}
	}

	if detectedLang == "" && lang != "" {
		detectedLang = lang
	}
	return finalizeASRResult(allRaw, detectedLang, totalDur), nil
}

func transcribeOpenAIChunkWithFallback(
	ctx context.Context,
	client *http.Client,
	endpoint, apiKey, model, lang string,
	preferDiarize bool,
	chunk audioChunk,
) (*openAITranscribeResponse, error) {
	type attemptCfg struct {
		responseFormat string
		chunkingAuto   bool
		timestamps     bool
	}

	var attempts []attemptCfg
	if preferDiarize {
		attempts = []attemptCfg{
			{responseFormat: "diarized_json", chunkingAuto: true, timestamps: false},
			{responseFormat: "verbose_json", chunkingAuto: false, timestamps: true},
			{responseFormat: "json", chunkingAuto: false, timestamps: false},
		}
	} else {
		attempts = []attemptCfg{
			{responseFormat: "verbose_json", chunkingAuto: false, timestamps: true},
			{responseFormat: "json", chunkingAuto: false, timestamps: false},
		}
	}

	var lastErr error
	for i, att := range attempts {
		res, status, err := doOpenAITranscribeOnce(ctx, client, endpoint, apiKey, model, lang, att.responseFormat, att.chunkingAuto, att.timestamps, chunk)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if status != http.StatusBadRequest || i == len(attempts)-1 {
			break
		}
	}
	return nil, lastErr
}

func doOpenAITranscribeOnce(
	ctx context.Context,
	client *http.Client,
	endpoint, apiKey, model, lang, responseFormat string,
	chunkingAuto, timestamps bool,
	chunk audioChunk,
) (*openAITranscribeResponse, int, error) {
	tmpFile, err := os.CreateTemp("", "storyhub-asr-req-*.multipart")
	if err != nil {
		return nil, 0, err
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	mw := multipart.NewWriter(tmpFile)
	_ = mw.WriteField("model", model)
	if responseFormat != "" {
		_ = mw.WriteField("response_format", responseFormat)
	}
	if lang != "" {
		_ = mw.WriteField("language", lang)
	}
	if chunkingAuto {
		_ = mw.WriteField("chunking_strategy", "auto")
	}
	if timestamps {
		_ = mw.WriteField("timestamp_granularities[]", "segment")
	}

	part, err := mw.CreateFormFile("file", filepath.Base(chunk.Path))
	if err != nil {
		return nil, 0, err
	}
	srcFile, err := os.Open(chunk.Path)
	if err != nil {
		return nil, 0, err
	}
	_, copyErr := io.Copy(part, srcFile)
	_ = srcFile.Close()
	if copyErr != nil {
		return nil, 0, copyErr
	}
	contentType := mw.FormDataContentType()
	if err := mw.Close(); err != nil {
		return nil, 0, err
	}

	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		return nil, 0, err
	}
	fi, err := tmpFile.Stat()
	if err != nil {
		return nil, 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, tmpFile)
	if err != nil {
		return nil, 0, err
	}
	req.ContentLength = fi.Size()
	if key := strings.TrimSpace(apiKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("请求 OpenAI 兼容转写接口失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024*1024))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("读取转写响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("ASR 接口返回 HTTP %d: %s", resp.StatusCode, truncateErrText(string(body)))
	}

	var parsed openAITranscribeResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("解析 ASR 响应 JSON 失败: %w", err)
	}
	return &parsed, resp.StatusCode, nil
}

func stringifySpeaker(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(val)
	case float64:
		return strconv.FormatInt(int64(val), 10)
	case int:
		return strconv.Itoa(val)
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", val))
	}
}
