package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
)

// GetAISettings loads persisted AI settings from SQLite (cached in memory), decrypting stored API keys.
func (s *Store) GetAISettings(ctx context.Context) (config.AISettings, error) {
	s.cacheMu.RLock()
	if s.aiSettings != nil {
		cached := *s.aiSettings
		s.cacheMu.RUnlock()
		return cached, nil
	}
	s.cacheMu.RUnlock()

	res := config.DefaultAISettings()
	rows, err := s.reader().QueryContext(ctx, `SELECT key, value FROM settings WHERE key LIKE 'ai_%'`)
	if err != nil {
		return res, err
	}
	defer rows.Close()

	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return res, err
		}
		switch k {
		case "ai_enabled":
			res.Enabled = config.ParseBool(v, res.Enabled)
		case "ai_use_proxy":
			res.UseProxy = config.ParseBool(v, res.UseProxy)
		case "ai_asr_provider":
			res.ASRProvider = config.NormalizeASRProvider(v)
		case "ai_asr_base_url":
			res.ASRBaseURL = strings.TrimSpace(v)
		case "ai_asr_api_key_enc":
			if strings.TrimSpace(v) != "" {
				if plain, decErr := crypto.Decrypt(s.key, v); decErr == nil {
					res.ASRAPIKey = strings.TrimSpace(plain)
				}
			}
		case "ai_asr_model":
			if t := strings.TrimSpace(v); t != "" {
				res.ASRModel = t
			}
		case "ai_asr_language":
			if t := strings.TrimSpace(v); t != "" {
				res.ASRLanguage = t
			}
		case "ai_asr_diarize":
			res.ASRDiarize = config.ParseBool(v, res.ASRDiarize)
		case "ai_llm_base_url":
			if t := strings.TrimSpace(v); t != "" {
				res.LLMBaseURL = t
			}
		case "ai_llm_api_key_enc":
			if strings.TrimSpace(v) != "" {
				if plain, decErr := crypto.Decrypt(s.key, v); decErr == nil {
					res.LLMAPIKey = strings.TrimSpace(plain)
				}
			}
		case "ai_llm_model":
			if t := strings.TrimSpace(v); t != "" {
				res.LLMModel = t
			}
		case "ai_summary_language":
			if t := strings.TrimSpace(v); t != "" {
				res.SummaryLanguage = t
			}
		}
	}
	if err := rows.Err(); err != nil {
		return res, err
	}

	if res.ASRModel == "" {
		if res.ASRProvider == config.ASRProviderOpenAI {
			res.ASRModel = config.DefaultOpenAIASRModel
		} else {
			res.ASRModel = config.DefaultDeepgramModel
		}
	}
	if res.LLMBaseURL == "" {
		res.LLMBaseURL = config.DefaultOpenAIBaseURL
	}
	if res.LLMModel == "" {
		res.LLMModel = config.DefaultLLMModel
	}
	if res.ASRLanguage == "" {
		res.ASRLanguage = "auto"
	}
	if res.SummaryLanguage == "" {
		res.SummaryLanguage = "zh-CN"
	}
	stored := res
	s.cacheMu.Lock()
	s.aiSettings = &stored
	s.cacheMu.Unlock()
	return res, nil
}

// SaveAISettings persists AI settings into the settings table, encrypting API keys via AES-GCM.
func (s *Store) SaveAISettings(ctx context.Context, st config.AISettings) error {
	provider := config.NormalizeASRProvider(st.ASRProvider)
	asrModel := strings.TrimSpace(st.ASRModel)
	if asrModel == "" {
		if provider == config.ASRProviderOpenAI {
			asrModel = config.DefaultOpenAIASRModel
		} else {
			asrModel = config.DefaultDeepgramModel
		}
	}
	asrLang := strings.TrimSpace(st.ASRLanguage)
	if asrLang == "" {
		asrLang = "auto"
	}
	llmBase := strings.TrimRight(strings.TrimSpace(st.LLMBaseURL), "/")
	if llmBase == "" {
		llmBase = config.DefaultOpenAIBaseURL
	}
	llmModel := strings.TrimSpace(st.LLMModel)
	if llmModel == "" {
		llmModel = config.DefaultLLMModel
	}
	sumLang := strings.TrimSpace(st.SummaryLanguage)
	if sumLang == "" {
		sumLang = "zh-CN"
	}

	asrKeyEnc := ""
	if trimmed := strings.TrimSpace(st.ASRAPIKey); trimmed != "" {
		var err error
		asrKeyEnc, err = crypto.Encrypt(s.key, trimmed)
		if err != nil {
			return fmt.Errorf("encrypt asr key: %w", err)
		}
	}
	llmKeyEnc := ""
	if trimmed := strings.TrimSpace(st.LLMAPIKey); trimmed != "" {
		var err error
		llmKeyEnc, err = crypto.Encrypt(s.key, trimmed)
		if err != nil {
			return fmt.Errorf("encrypt llm key: %w", err)
		}
	}

	pairs := map[string]string{
		"ai_enabled":          fmt.Sprintf("%v", st.Enabled),
		"ai_use_proxy":        fmt.Sprintf("%v", st.UseProxy),
		"ai_asr_provider":     provider,
		"ai_asr_base_url":     strings.TrimRight(strings.TrimSpace(st.ASRBaseURL), "/"),
		"ai_asr_api_key_enc":  asrKeyEnc,
		"ai_asr_model":        asrModel,
		"ai_asr_language":     asrLang,
		"ai_asr_diarize":      fmt.Sprintf("%v", st.ASRDiarize),
		"ai_llm_base_url":     llmBase,
		"ai_llm_api_key_enc":  llmKeyEnc,
		"ai_llm_model":        llmModel,
		"ai_summary_language": sumLang,
	}

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for k, v := range pairs {
		if _, err := stmt.ExecContext(ctx, k, v); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.cacheMu.Lock()
	s.aiSettings = nil
	s.cacheMu.Unlock()
	return nil
}

// GetPodcastEpisodeAI fetches persisted transcript and chapter summary data for a podcast episode.
func (s *Store) GetPodcastEpisodeAI(ctx context.Context, episodeID string) (*PodcastEpisodeAI, error) {
	var (
		rec             PodcastEpisodeAI
		hasDiarInt      int
		speakerNamesRaw string
		segmentsRaw     string
		keyPointsRaw    string
		chaptersRaw     string
		translationsRaw string
	)
	err := s.reader().QueryRowContext(ctx, `
		SELECT
			episode_id, podcast_id, transcript_status, transcript_stage, transcript_error,
			transcript_provider, transcript_model, transcript_language, transcript_duration_sec,
			has_diarization, speaker_count, speaker_names_json, segments_json, transcript_text, transcribed_at,
			summary_status, summary_error, summary_model, overview, key_points_json, chapters_json, summarized_at,
			translation_status, translation_error, translation_model, translation_target_lang, translations_json, translated_at,
			created_at, updated_at
		FROM podcast_episode_ai
		WHERE episode_id = ?`, episodeID,
	).Scan(
		&rec.EpisodeID, &rec.PodcastID, &rec.TranscriptStatus, &rec.TranscriptStage, &rec.TranscriptError,
		&rec.TranscriptProvider, &rec.TranscriptModel, &rec.TranscriptLanguage, &rec.TranscriptDurationSec,
		&hasDiarInt, &rec.SpeakerCount, &speakerNamesRaw, &segmentsRaw, &rec.TranscriptText, &rec.TranscribedAt,
		&rec.SummaryStatus, &rec.SummaryError, &rec.SummaryModel, &rec.Overview, &keyPointsRaw, &chaptersRaw, &rec.SummarizedAt,
		&rec.TranslationStatus, &rec.TranslationError, &rec.TranslationModel, &rec.TranslationTargetLang, &translationsRaw, &rec.TranslatedAt,
		&rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	rec.HasDiarization = hasDiarInt == 1
	rec.SpeakerNames = make(map[string]string)
	if speakerNamesRaw != "" {
		_ = json.Unmarshal([]byte(speakerNamesRaw), &rec.SpeakerNames)
		if rec.SpeakerNames == nil {
			rec.SpeakerNames = make(map[string]string)
		}
	}
	rec.Segments = make([]TranscriptSegment, 0)
	if segmentsRaw != "" {
		_ = json.Unmarshal([]byte(segmentsRaw), &rec.Segments)
		if rec.Segments == nil {
			rec.Segments = make([]TranscriptSegment, 0)
		}
	}
	if translationsRaw != "" {
		var trMap map[string]string
		if json.Unmarshal([]byte(translationsRaw), &trMap) == nil && len(trMap) > 0 {
			for i := range rec.Segments {
				if tr, ok := trMap[strconv.Itoa(rec.Segments[i].ID)]; ok && tr != "" {
					rec.Segments[i].TranslatedText = tr
				}
			}
		}
	}
	rec.KeyPoints = make([]string, 0)
	if keyPointsRaw != "" {
		_ = json.Unmarshal([]byte(keyPointsRaw), &rec.KeyPoints)
		if rec.KeyPoints == nil {
			rec.KeyPoints = make([]string, 0)
		}
	}
	rec.Chapters = make([]AIChapter, 0)
	if chaptersRaw != "" {
		_ = json.Unmarshal([]byte(chaptersRaw), &rec.Chapters)
		if rec.Chapters == nil {
			rec.Chapters = make([]AIChapter, 0)
		}
	}
	return &rec, nil
}

// UpsertPodcastEpisodeAITranscriptState updates or inserts the transcript job status and stage.
func (s *Store) UpsertPodcastEpisodeAITranscriptState(ctx context.Context, episodeID, podcastID, status, stage, errMsg string) error {
	now := time.Now().Unix()
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO podcast_episode_ai (
			episode_id, podcast_id, transcript_status, transcript_stage, transcript_error,
			summary_status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, 'none', ?, ?)
		ON CONFLICT(episode_id) DO UPDATE SET
			podcast_id=excluded.podcast_id,
			transcript_status=excluded.transcript_status,
			transcript_stage=excluded.transcript_stage,
			transcript_error=excluded.transcript_error,
			updated_at=excluded.updated_at`,
		episodeID, podcastID, status, stage, errMsg, now, now,
	)
	return err
}

// SavePodcastEpisodeAITranscriptResult persists completed ASR segments while preserving existing speaker labels.
func (s *Store) SavePodcastEpisodeAITranscriptResult(
	ctx context.Context,
	episodeID, podcastID, provider, model, lang string,
	durationSec float64,
	hasDiarization bool,
	speakerCount int,
	segments []TranscriptSegment,
	plainText string,
) error {
	if segments == nil {
		segments = []TranscriptSegment{}
	}
	segBytes, err := json.Marshal(segments)
	if err != nil {
		return err
	}

	now := time.Now().Unix()
	_, err = s.writer.ExecContext(ctx, `
		INSERT INTO podcast_episode_ai (
			episode_id, podcast_id, transcript_status, transcript_stage, transcript_error,
			transcript_provider, transcript_model, transcript_language, transcript_duration_sec,
			has_diarization, speaker_count, speaker_names_json, segments_json, transcript_text, transcribed_at,
			summary_status, created_at, updated_at
		) VALUES (?, ?, 'completed', 'done', '', ?, ?, ?, ?, ?, ?, '{}', ?, ?, ?, 'none', ?, ?)
		ON CONFLICT(episode_id) DO UPDATE SET
			podcast_id=excluded.podcast_id,
			transcript_status='completed',
			transcript_stage='done',
			transcript_error='',
			transcript_provider=excluded.transcript_provider,
			transcript_model=excluded.transcript_model,
			transcript_language=excluded.transcript_language,
			transcript_duration_sec=excluded.transcript_duration_sec,
			has_diarization=excluded.has_diarization,
			speaker_count=excluded.speaker_count,
			speaker_names_json=CASE
				WHEN podcast_episode_ai.speaker_names_json NOT IN ('', '{}') THEN podcast_episode_ai.speaker_names_json
				ELSE excluded.speaker_names_json
			END,
			segments_json=excluded.segments_json,
			transcript_text=excluded.transcript_text,
			transcribed_at=excluded.transcribed_at,
			translation_status='none',
			translation_error='',
			translation_model='',
			translation_target_lang='',
			translations_json='{}',
			translated_at=0,
			updated_at=excluded.updated_at`,
		episodeID, podcastID, provider, model, lang, durationSec,
		boolToInt(hasDiarization), speakerCount, string(segBytes), plainText, now,
		now, now,
	)
	return err
}

// UpdatePodcastEpisodeAISummaryState updates the summary status and optional error message.
func (s *Store) UpdatePodcastEpisodeAISummaryState(ctx context.Context, episodeID, podcastID, status, errMsg string) error {
	now := time.Now().Unix()
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO podcast_episode_ai (
			episode_id, podcast_id, transcript_status, summary_status, summary_error, created_at, updated_at
		) VALUES (?, ?, 'none', ?, ?, ?, ?)
		ON CONFLICT(episode_id) DO UPDATE SET
			podcast_id=excluded.podcast_id,
			summary_status=excluded.summary_status,
			summary_error=excluded.summary_error,
			updated_at=excluded.updated_at`,
		episodeID, podcastID, status, errMsg, now, now,
	)
	return err
}

// SavePodcastEpisodeAISummaryResult persists completed chapter summaries, overview, and key points.
func (s *Store) SavePodcastEpisodeAISummaryResult(
	ctx context.Context,
	episodeID, podcastID, model, overview string,
	keyPoints []string,
	chapters []AIChapter,
) error {
	if keyPoints == nil {
		keyPoints = []string{}
	}
	if chapters == nil {
		chapters = []AIChapter{}
	}
	kpBytes, err := json.Marshal(keyPoints)
	if err != nil {
		return err
	}
	chBytes, err := json.Marshal(chapters)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	_, err = s.writer.ExecContext(ctx, `
		INSERT INTO podcast_episode_ai (
			episode_id, podcast_id, transcript_status, summary_status, summary_error,
			summary_model, overview, key_points_json, chapters_json, summarized_at,
			created_at, updated_at
		) VALUES (?, ?, 'none', 'completed', '', ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(episode_id) DO UPDATE SET
			podcast_id=excluded.podcast_id,
			summary_status='completed',
			summary_error='',
			summary_model=excluded.summary_model,
			overview=excluded.overview,
			key_points_json=excluded.key_points_json,
			chapters_json=excluded.chapters_json,
			summarized_at=excluded.summarized_at,
			updated_at=excluded.updated_at`,
		episodeID, podcastID, model, overview, string(kpBytes), string(chBytes), now, now, now,
	)
	return err
}

// UpdatePodcastEpisodeAITranslationState updates translation status and optional target language/error.
func (s *Store) UpdatePodcastEpisodeAITranslationState(ctx context.Context, episodeID, podcastID, status, targetLang, errMsg string) error {
	now := time.Now().Unix()
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO podcast_episode_ai (
			episode_id, podcast_id, transcript_status, summary_status,
			translation_status, translation_target_lang, translation_error, created_at, updated_at
		) VALUES (?, ?, 'none', 'none', ?, ?, ?, ?, ?)
		ON CONFLICT(episode_id) DO UPDATE SET
			podcast_id=excluded.podcast_id,
			translation_status=excluded.translation_status,
			translation_target_lang=CASE WHEN excluded.translation_target_lang != '' THEN excluded.translation_target_lang ELSE podcast_episode_ai.translation_target_lang END,
			translation_error=excluded.translation_error,
			updated_at=excluded.updated_at`,
		episodeID, podcastID, status, targetLang, errMsg, now, now,
	)
	return err
}

// SavePodcastEpisodeAITranslationResult persists completed segment translations keyed by segment ID string.
func (s *Store) SavePodcastEpisodeAITranslationResult(
	ctx context.Context,
	episodeID, podcastID, model, targetLang string,
	translations map[string]string,
) error {
	if translations == nil {
		translations = map[string]string{}
	}
	trBytes, err := json.Marshal(translations)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	_, err = s.writer.ExecContext(ctx, `
		INSERT INTO podcast_episode_ai (
			episode_id, podcast_id, transcript_status, summary_status,
			translation_status, translation_error, translation_model, translation_target_lang, translations_json, translated_at,
			created_at, updated_at
		) VALUES (?, ?, 'none', 'none', 'completed', '', ?, ?, ?, ?, ?, ?)
		ON CONFLICT(episode_id) DO UPDATE SET
			podcast_id=excluded.podcast_id,
			translation_status='completed',
			translation_error='',
			translation_model=excluded.translation_model,
			translation_target_lang=excluded.translation_target_lang,
			translations_json=excluded.translations_json,
			translated_at=excluded.translated_at,
			updated_at=excluded.updated_at`,
		episodeID, podcastID, model, targetLang, string(trBytes), now, now, now,
	)
	return err
}

// UpdatePodcastEpisodeAISpeakerNames saves custom display names mapped from raw speaker IDs.
func (s *Store) UpdatePodcastEpisodeAISpeakerNames(ctx context.Context, episodeID string, names map[string]string) error {
	cleaned := make(map[string]string, len(names))
	for k, v := range names {
		kk := strings.TrimSpace(k)
		vv := strings.TrimSpace(v)
		if kk != "" && vv != "" {
			cleaned[kk] = vv
		}
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return err
	}
	res, err := s.writer.ExecContext(ctx, `
		UPDATE podcast_episode_ai
		SET speaker_names_json = ?, updated_at = ?
		WHERE episode_id = ?`,
		string(raw), time.Now().Unix(), episodeID,
	)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeletePodcastEpisodeAI removes all persisted AI transcript/summary records for an episode.
func (s *Store) DeletePodcastEpisodeAI(ctx context.Context, episodeID string) error {
	_, err := s.writer.ExecContext(ctx, `DELETE FROM podcast_episode_ai WHERE episode_id = ?`, episodeID)
	return err
}

// ResetStalePodcastAIJobs marks orphaned queued/processing AI jobs as failed after a server restart.
func (s *Store) ResetStalePodcastAIJobs(ctx context.Context) error {
	now := time.Now().Unix()
	msg := "服务重启，任务已中断，请重新触发"
	_, err := s.writer.ExecContext(ctx, `
		UPDATE podcast_episode_ai
		SET
			transcript_status = CASE WHEN transcript_status IN ('queued', 'processing') THEN 'failed' ELSE transcript_status END,
			transcript_stage  = CASE WHEN transcript_status IN ('queued', 'processing') THEN '' ELSE transcript_stage END,
			transcript_error  = CASE WHEN transcript_status IN ('queued', 'processing') THEN ? ELSE transcript_error END,
			summary_status    = CASE WHEN summary_status IN ('queued', 'processing') THEN 'failed' ELSE summary_status END,
			summary_error     = CASE WHEN summary_status IN ('queued', 'processing') THEN ? ELSE summary_error END,
			translation_status = CASE WHEN translation_status IN ('queued', 'processing') THEN 'failed' ELSE translation_status END,
			translation_error  = CASE WHEN translation_status IN ('queued', 'processing') THEN ? ELSE translation_error END,
			updated_at = ?
		WHERE transcript_status IN ('queued', 'processing')
			OR summary_status IN ('queued', 'processing')
			OR translation_status IN ('queued', 'processing')`,
		msg, msg, msg, now,
	)
	return err
}
