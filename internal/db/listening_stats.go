package db

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"
)

const (
	listeningSessionMergeWindowSec int64 = 600
	maxListeningDeltaSec                 = 1800
)

// ListeningDeltaInput records an incremental listening duration and/or completion event.
type ListeningDeltaInput struct {
	Username    string
	MediaType   string // "book" | "podcast"
	BookID      string
	PodcastID   string
	EpisodeID   string
	ListenedSec int
	Completed   bool
	Source      string // "web" | "abs"
	DeviceID    string
	AtUnix      int64
}

// ListeningStatsFilter configures range, timezone, and library permission scoping for statistics queries.
type ListeningStatsFilter struct {
	Username      string
	RangeKey      string // "7d" | "30d" | "90d" | "year" | "all"
	TZOffsetMin   int
	AllowBooks    bool
	AllowPodcasts bool
	Now           time.Time
}

type ListeningSummary struct {
	TotalSec                     int `json:"totalSec"`
	BookSec                      int `json:"bookSec"`
	PodcastSec                   int `json:"podcastSec"`
	SessionCount                 int `json:"sessionCount"`
	ActiveDays                   int `json:"activeDays"`
	AvgDailySec                  int `json:"avgDailySec"`
	CurrentStreakDays            int `json:"currentStreakDays"`
	LongestStreakDays            int `json:"longestStreakDays"`
	BooksFinishedTotal           int `json:"booksFinishedTotal"`
	PodcastEpisodesFinishedTotal int `json:"podcastEpisodesFinishedTotal"`
}

type DailyListeningPoint struct {
	Date       string `json:"date"`
	BookSec    int    `json:"bookSec"`
	PodcastSec int    `json:"podcastSec"`
	TotalSec   int    `json:"totalSec"`
	Sessions   int    `json:"sessions"`
}

type HourlyListeningBucket struct {
	Hour     int `json:"hour"`
	TotalSec int `json:"totalSec"`
	Sessions int `json:"sessions"`
}

type TopBookStat struct {
	BookID        string  `json:"bookId"`
	Title         string  `json:"title"`
	Author        string  `json:"author"`
	Narrator      string  `json:"narrator"`
	CoverArtID    string  `json:"coverArtId"`
	ListenedSec   int     `json:"listenedSec"`
	Sessions      int     `json:"sessions"`
	ProgressRatio float64 `json:"progressRatio"`
	IsFinished    bool    `json:"isFinished"`
}

type TopFacetStat struct {
	Name        string `json:"name"`
	ListenedSec int    `json:"listenedSec"`
	Sessions    int    `json:"sessions"`
	ItemCount   int    `json:"itemCount"`
}

type TopPodcastStat struct {
	PodcastID   string `json:"podcastId"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	CoverArtID  string `json:"coverArtId"`
	ListenedSec int    `json:"listenedSec"`
	Sessions    int    `json:"sessions"`
}

type ListeningStatsOverview struct {
	Range              string                  `json:"range"`
	RangeStart         int64                   `json:"rangeStart"`
	RangeEnd           int64                   `json:"rangeEnd"`
	Summary            ListeningSummary        `json:"summary"`
	DailyTrend         []DailyListeningPoint   `json:"dailyTrend"`
	HourlyDistribution []HourlyListeningBucket `json:"hourlyDistribution"`
	TopBooks           []TopBookStat           `json:"topBooks"`
	TopAuthors         []TopFacetStat          `json:"topAuthors"`
	TopNarrators       []TopFacetStat          `json:"topNarrators"`
	TopPodcasts        []TopPodcastStat        `json:"topPodcasts"`
}

type ListeningHistoryItem struct {
	ID          int64  `json:"id"`
	MediaType   string `json:"mediaType"` // "book" | "podcast"
	BookID      string `json:"bookId"`
	PodcastID   string `json:"podcastId"`
	EpisodeID   string `json:"episodeId"`
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	CoverID     string `json:"coverId"`
	CoverArtID  string `json:"coverArtId"`
	ListenedSec int    `json:"listenedSec"`
	Completed   bool   `json:"completed"`
	Source      string `json:"source"`
	StartedAt   int64  `json:"startedAt"`
	EndedAt     int64  `json:"endedAt"`
}

// NormalizeListeningRange validates a stats range key, defaulting to "30d".
func NormalizeListeningRange(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "7d", "30d", "90d", "year", "all":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "30d"
	}
}

func clampTZOffsetMin(offset int) int {
	if offset < -720 {
		return -720
	}
	if offset > 840 {
		return 840
	}
	return offset
}

// RecordListeningDelta appends listening duration and completion state, merging events for the same
// user and episode within a 10-minute rolling window.
func (s *Store) RecordListeningDelta(ctx context.Context, in ListeningDeltaInput) error {
	if in.Username == "" || (in.MediaType != "book" && in.MediaType != "podcast") {
		return nil
	}
	sec := in.ListenedSec
	if sec < 0 {
		sec = 0
	}
	if sec > maxListeningDeltaSec {
		sec = maxListeningDeltaSec
	}
	if sec == 0 && !in.Completed {
		return nil
	}

	source := strings.ToLower(strings.TrimSpace(in.Source))
	if source != "abs" {
		source = "web"
	}
	at := in.AtUnix
	if at <= 0 {
		at = time.Now().Unix()
	}
	compInt := boolToInt(in.Completed)
	mergeCutoff := at - listeningSessionMergeWindowSec

	var existingID int64
	err := s.writer.QueryRowContext(ctx, `
		SELECT id FROM listening_events
		WHERE username = ? AND media_type = ? AND book_id = ? AND podcast_id = ? AND episode_id = ?
			AND ended_at >= ?
		ORDER BY ended_at DESC, id DESC
		LIMIT 1`,
		in.Username, in.MediaType, in.BookID, in.PodcastID, in.EpisodeID, mergeCutoff,
	).Scan(&existingID)
	if err == nil && existingID > 0 {
		_, updErr := s.writer.ExecContext(ctx, `
			UPDATE listening_events
			SET listened_sec = listened_sec + ?,
				completed = MAX(completed, ?),
				ended_at = MAX(ended_at, ?)
			WHERE id = ?`,
			sec, compInt, at, existingID,
		)
		return updErr
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	startedAt := at - int64(sec)
	if startedAt < 0 {
		startedAt = at
	}
	_, insErr := s.writer.ExecContext(ctx, `
		INSERT INTO listening_events (
			username, media_type, book_id, podcast_id, episode_id,
			listened_sec, completed, source, device_id, started_at, ended_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Username, in.MediaType, in.BookID, in.PodcastID, in.EpisodeID,
		sec, compInt, source, strings.TrimSpace(in.DeviceID), startedAt, at,
	)
	return insErr
}

func computeStreaks(dayKeys map[string]struct{}, today time.Time, loc *time.Location) (current, longest int) {
	if len(dayKeys) == 0 {
		return 0, 0
	}
	sorted := make([]string, 0, len(dayKeys))
	for k := range dayKeys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	prevDate := time.Time{}
	run := 0
	for i, k := range sorted {
		d, err := time.ParseInLocation("2006-01-02", k, loc)
		if err != nil {
			continue
		}
		if i > 0 && !prevDate.IsZero() && d.Equal(prevDate.AddDate(0, 0, 1)) {
			run++
		} else {
			run = 1
		}
		if run > longest {
			longest = run
		}
		prevDate = d
	}

	todayDay := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	cursor := todayDay
	if _, ok := dayKeys[cursor.Format("2006-01-02")]; !ok {
		cursor = cursor.AddDate(0, 0, -1)
		if _, okY := dayKeys[cursor.Format("2006-01-02")]; !okY {
			return 0, longest
		}
	}
	for {
		if _, ok := dayKeys[cursor.Format("2006-01-02")]; !ok {
			break
		}
		current++
		cursor = cursor.AddDate(0, 0, -1)
	}
	return current, longest
}

func mediaTypeClause(allowBooks, allowPodcasts bool, alias string) (string, []any) {
	col := "media_type"
	if alias != "" {
		col = alias + ".media_type"
	}
	switch {
	case allowBooks && allowPodcasts:
		return "", nil
	case allowBooks:
		return col + " = ?", []any{"book"}
	case allowPodcasts:
		return col + " = ?", []any{"podcast"}
	default:
		return "1 = 0", nil
	}
}

func emptyOverview(rangeKey string, rangeStart, rangeEnd int64) ListeningStatsOverview {
	hourly := make([]HourlyListeningBucket, 24)
	for h := 0; h < 24; h++ {
		hourly[h] = HourlyListeningBucket{Hour: h}
	}
	return ListeningStatsOverview{
		Range:              rangeKey,
		RangeStart:         rangeStart,
		RangeEnd:           rangeEnd,
		DailyTrend:         []DailyListeningPoint{},
		HourlyDistribution: hourly,
		TopBooks:           []TopBookStat{},
		TopAuthors:         []TopFacetStat{},
		TopNarrators:       []TopFacetStat{},
		TopPodcasts:        []TopPodcastStat{},
	}
}

// GetListeningStats aggregates listening time, daily trend, hourly distribution, streaks, and top items.
func (s *Store) GetListeningStats(ctx context.Context, f ListeningStatsFilter) (ListeningStatsOverview, error) {
	rangeKey := NormalizeListeningRange(f.RangeKey)
	now := f.Now
	if now.IsZero() {
		now = time.Now()
	}
	loc := time.FixedZone("client", clampTZOffsetMin(f.TZOffsetMin)*60)
	localNow := now.In(loc)
	todayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
	rangeEnd := now.Unix()

	var rangeStart int64
	continuousDays := 0
	switch rangeKey {
	case "7d":
		continuousDays = 7
		rangeStart = todayStart.AddDate(0, 0, -6).Unix()
	case "30d":
		continuousDays = 30
		rangeStart = todayStart.AddDate(0, 0, -29).Unix()
	case "90d":
		continuousDays = 90
		rangeStart = todayStart.AddDate(0, 0, -89).Unix()
	case "year":
		yearStart := time.Date(localNow.Year(), 1, 1, 0, 0, 0, 0, loc)
		rangeStart = yearStart.Unix()
	case "all":
		rangeStart = 0
	}

	out := emptyOverview(rangeKey, rangeStart, rangeEnd)
	if !f.AllowBooks && !f.AllowPodcasts {
		return out, nil
	}

	typeCond, typeArgs := mediaTypeClause(f.AllowBooks, f.AllowPodcasts, "")

	// 1. All-time active dates for streaks
	streakWhere := []string{"username = ?", "listened_sec > 0"}
	streakArgs := []any{f.Username}
	if typeCond != "" {
		streakWhere = append(streakWhere, typeCond)
		streakArgs = append(streakArgs, typeArgs...)
	}
	sRows, err := s.reader().QueryContext(ctx,
		`SELECT ended_at FROM listening_events WHERE `+strings.Join(streakWhere, " AND "),
		streakArgs...,
	)
	if err != nil {
		return out, err
	}
	allDayKeys := make(map[string]struct{})
	for sRows.Next() {
		var endedAt int64
		if err := sRows.Scan(&endedAt); err != nil {
			_ = sRows.Close()
			return out, err
		}
		if endedAt > 0 {
			allDayKeys[time.Unix(endedAt, 0).In(loc).Format("2006-01-02")] = struct{}{}
		}
	}
	_ = sRows.Close()
	if err := sRows.Err(); err != nil {
		return out, err
	}
	curStreak, longestStreak := computeStreaks(allDayKeys, localNow, loc)
	out.Summary.CurrentStreakDays = curStreak
	out.Summary.LongestStreakDays = longestStreak

	// 2. Total finished counts (scoped by permissions)
	if f.AllowBooks {
		_ = s.reader().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM playback_progress WHERE username = ? AND is_finished = 1`,
			f.Username,
		).Scan(&out.Summary.BooksFinishedTotal)
	}
	if f.AllowPodcasts {
		_ = s.reader().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM podcast_progress WHERE username = ? AND is_finished = 1`,
			f.Username,
		).Scan(&out.Summary.PodcastEpisodesFinishedTotal)
	}

	// 3. Events within selected range
	evWhere := []string{"username = ?"}
	evArgs := []any{f.Username}
	if rangeStart > 0 {
		evWhere = append(evWhere, "ended_at >= ?")
		evArgs = append(evArgs, rangeStart)
	}
	if typeCond != "" {
		evWhere = append(evWhere, typeCond)
		evArgs = append(evArgs, typeArgs...)
	}

	rows, err := s.reader().QueryContext(ctx,
		`SELECT media_type, book_id, podcast_id, listened_sec, ended_at
		 FROM listening_events
		 WHERE `+strings.Join(evWhere, " AND "),
		evArgs...,
	)
	if err != nil {
		return out, err
	}

	dailyMap := make(map[string]*DailyListeningPoint)
	rangeActiveDays := make(map[string]struct{})
	type aggCount struct {
		sec      int
		sessions int
	}
	bookAgg := make(map[string]*aggCount)
	podAgg := make(map[string]*aggCount)

	for rows.Next() {
		var mediaType, bookID, podID string
		var sec int
		var endedAt int64
		if err := rows.Scan(&mediaType, &bookID, &podID, &sec, &endedAt); err != nil {
			_ = rows.Close()
			return out, err
		}
		if sec <= 0 {
			continue
		}
		out.Summary.TotalSec += sec
		out.Summary.SessionCount++

		localT := time.Unix(endedAt, 0).In(loc)
		dayKey := localT.Format("2006-01-02")
		rangeActiveDays[dayKey] = struct{}{}

		dp, ok := dailyMap[dayKey]
		if !ok {
			dp = &DailyListeningPoint{Date: dayKey}
			dailyMap[dayKey] = dp
		}
		dp.TotalSec += sec
		dp.Sessions++

		h := localT.Hour()
		if h >= 0 && h < 24 {
			out.HourlyDistribution[h].TotalSec += sec
			out.HourlyDistribution[h].Sessions++
		}

		if mediaType == "book" {
			out.Summary.BookSec += sec
			dp.BookSec += sec
			if bookID != "" {
				a, ok := bookAgg[bookID]
				if !ok {
					a = &aggCount{}
					bookAgg[bookID] = a
				}
				a.sec += sec
				a.sessions++
			}
		} else if mediaType == "podcast" {
			out.Summary.PodcastSec += sec
			dp.PodcastSec += sec
			if podID != "" {
				a, ok := podAgg[podID]
				if !ok {
					a = &aggCount{}
					podAgg[podID] = a
				}
				a.sec += sec
				a.sessions++
			}
		}
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	out.Summary.ActiveDays = len(rangeActiveDays)
	if out.Summary.ActiveDays > 0 {
		out.Summary.AvgDailySec = out.Summary.TotalSec / out.Summary.ActiveDays
	}

	// Build daily trend slice
	if continuousDays > 0 {
		startDay := todayStart.AddDate(0, 0, -(continuousDays - 1))
		out.DailyTrend = make([]DailyListeningPoint, 0, continuousDays)
		for i := 0; i < continuousDays; i++ {
			k := startDay.AddDate(0, 0, i).Format("2006-01-02")
			if dp, ok := dailyMap[k]; ok {
				out.DailyTrend = append(out.DailyTrend, *dp)
			} else {
				out.DailyTrend = append(out.DailyTrend, DailyListeningPoint{Date: k})
			}
		}
	} else {
		keys := make([]string, 0, len(dailyMap))
		for k := range dailyMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > 90 {
			keys = keys[len(keys)-90:]
		}
		out.DailyTrend = make([]DailyListeningPoint, 0, len(keys))
		for _, k := range keys {
			out.DailyTrend = append(out.DailyTrend, *dailyMap[k])
		}
	}

	// 4. Hydrate Top Books, Authors, Narrators
	if f.AllowBooks && len(bookAgg) > 0 {
		ids := make([]string, 0, len(bookAgg))
		for id := range bookAgg {
			ids = append(ids, id)
		}
		ph := strings.Repeat("?,", len(ids)-1) + "?"
		args := make([]any, 0, 1+len(ids))
		args = append(args, f.Username)
		for _, id := range ids {
			args = append(args, id)
		}
		bRows, err := s.reader().QueryContext(ctx, `
			SELECT b.id, b.title, b.author, b.narrator, b.cover_art_id,
				COALESCE(p.progress_ratio, 0), COALESCE(p.is_finished, 0)
			FROM books b
			LEFT JOIN playback_progress p ON p.book_id = b.id AND p.username = ?
			WHERE b.id IN (`+ph+`)`,
			args...,
		)
		if err != nil {
			return out, err
		}
		authorAgg := make(map[string]*TopFacetStat)
		narratorAgg := make(map[string]*TopFacetStat)
		topBooks := make([]TopBookStat, 0, len(bookAgg))
		for bRows.Next() {
			var tb TopBookStat
			var isFin int
			if err := bRows.Scan(&tb.BookID, &tb.Title, &tb.Author, &tb.Narrator, &tb.CoverArtID, &tb.ProgressRatio, &isFin); err != nil {
				_ = bRows.Close()
				return out, err
			}
			a := bookAgg[tb.BookID]
			tb.ListenedSec = a.sec
			tb.Sessions = a.sessions
			tb.IsFinished = isFin == 1
			topBooks = append(topBooks, tb)

			if au := strings.TrimSpace(tb.Author); au != "" {
				fa, ok := authorAgg[au]
				if !ok {
					fa = &TopFacetStat{Name: au}
					authorAgg[au] = fa
				}
				fa.ListenedSec += a.sec
				fa.Sessions += a.sessions
				fa.ItemCount++
			}
			if na := strings.TrimSpace(tb.Narrator); na != "" {
				fn, ok := narratorAgg[na]
				if !ok {
					fn = &TopFacetStat{Name: na}
					narratorAgg[na] = fn
				}
				fn.ListenedSec += a.sec
				fn.Sessions += a.sessions
				fn.ItemCount++
			}
		}
		_ = bRows.Close()
		sort.Slice(topBooks, func(i, j int) bool {
			if topBooks[i].ListenedSec != topBooks[j].ListenedSec {
				return topBooks[i].ListenedSec > topBooks[j].ListenedSec
			}
			return topBooks[i].Title < topBooks[j].Title
		})
		if len(topBooks) > 8 {
			topBooks = topBooks[:8]
		}
		out.TopBooks = topBooks

		sortFacets := func(m map[string]*TopFacetStat, capN int) []TopFacetStat {
			res := make([]TopFacetStat, 0, len(m))
			for _, v := range m {
				res = append(res, *v)
			}
			sort.Slice(res, func(i, j int) bool {
				if res[i].ListenedSec != res[j].ListenedSec {
					return res[i].ListenedSec > res[j].ListenedSec
				}
				return res[i].Name < res[j].Name
			})
			if len(res) > capN {
				res = res[:capN]
			}
			return res
		}
		out.TopAuthors = sortFacets(authorAgg, 6)
		out.TopNarrators = sortFacets(narratorAgg, 6)
	}

	// 5. Hydrate Top Podcasts
	if f.AllowPodcasts && len(podAgg) > 0 {
		ids := make([]string, 0, len(podAgg))
		for id := range podAgg {
			ids = append(ids, id)
		}
		ph := strings.Repeat("?,", len(ids)-1) + "?"
		args := make([]any, 0, len(ids))
		for _, id := range ids {
			args = append(args, id)
		}
		pRows, err := s.reader().QueryContext(ctx, `
			SELECT id, title, author, cover_art_id FROM podcasts WHERE id IN (`+ph+`)`,
			args...,
		)
		if err != nil {
			return out, err
		}
		topPods := make([]TopPodcastStat, 0, len(podAgg))
		for pRows.Next() {
			var tp TopPodcastStat
			if err := pRows.Scan(&tp.PodcastID, &tp.Title, &tp.Author, &tp.CoverArtID); err != nil {
				_ = pRows.Close()
				return out, err
			}
			a := podAgg[tp.PodcastID]
			tp.ListenedSec = a.sec
			tp.Sessions = a.sessions
			topPods = append(topPods, tp)
		}
		_ = pRows.Close()
		sort.Slice(topPods, func(i, j int) bool {
			if topPods[i].ListenedSec != topPods[j].ListenedSec {
				return topPods[i].ListenedSec > topPods[j].ListenedSec
			}
			return topPods[i].Title < topPods[j].Title
		})
		if len(topPods) > 8 {
			topPods = topPods[:8]
		}
		out.TopPodcasts = topPods
	}

	return out, nil
}

// ListListeningHistory returns paginated listening sessions hydrated with book or podcast metadata.
func (s *Store) ListListeningHistory(
	ctx context.Context,
	username, mediaType string,
	allowBooks, allowPodcasts bool,
	offset, limit int,
) ([]ListeningHistoryItem, int, error) {
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if mt != "book" && mt != "podcast" {
		mt = "all"
	}
	effBooks := allowBooks && (mt == "all" || mt == "book")
	effPods := allowPodcasts && (mt == "all" || mt == "podcast")
	if !effBooks && !effPods {
		return []ListeningHistoryItem{}, 0, nil
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	where := []string{"le.username = ?"}
	args := []any{username}
	if tc, ta := mediaTypeClause(effBooks, effPods, "le"); tc != "" {
		where = append(where, tc)
		args = append(args, ta...)
	}
	whereSQL := " WHERE " + strings.Join(where, " AND ")

	var total int
	if err := s.reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM listening_events le`+whereSQL,
		args...,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	listArgs := make([]any, 0, len(args)+2)
	listArgs = append(listArgs, args...)
	listArgs = append(listArgs, limit, offset)

	rows, err := s.reader().QueryContext(ctx, `
		SELECT le.id, le.media_type, le.book_id, le.podcast_id, le.episode_id,
			le.listened_sec, le.completed, le.source, le.started_at, le.ended_at,
			COALESCE(b.title, ''), COALESCE(b.author, ''), COALESCE(b.narrator, ''), COALESCE(b.cover_art_id, ''),
			COALESCE(e.title, ''),
			COALESCE(p.title, ''), COALESCE(p.cover_art_id, ''),
			COALESCE(pe.title, '')
		FROM listening_events le
		LEFT JOIN books b ON le.media_type = 'book' AND b.id = le.book_id
		LEFT JOIN episodes e ON le.media_type = 'book' AND e.id = le.episode_id
		LEFT JOIN podcasts p ON le.media_type = 'podcast' AND p.id = le.podcast_id
		LEFT JOIN podcast_episodes pe ON le.media_type = 'podcast' AND pe.id = le.episode_id`+
		whereSQL+
		` ORDER BY le.ended_at DESC, le.id DESC LIMIT ? OFFSET ?`,
		listArgs...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]ListeningHistoryItem, 0)
	for rows.Next() {
		var it ListeningHistoryItem
		var compInt int
		var bTitle, bAuthor, bNarrator, bCover, eTitle, pTitle, pCover, peTitle string
		if err := rows.Scan(
			&it.ID, &it.MediaType, &it.BookID, &it.PodcastID, &it.EpisodeID,
			&it.ListenedSec, &compInt, &it.Source, &it.StartedAt, &it.EndedAt,
			&bTitle, &bAuthor, &bNarrator, &bCover,
			&eTitle,
			&pTitle, &pCover,
			&peTitle,
		); err != nil {
			return nil, 0, err
		}
		it.Completed = compInt == 1
		if it.MediaType == "book" {
			it.Title = bTitle
			if it.Title == "" {
				it.Title = "已移除的有声书"
			}
			parts := make([]string, 0, 2)
			if eTitle != "" {
				parts = append(parts, eTitle)
			}
			if bNarrator != "" {
				parts = append(parts, bNarrator)
			} else if bAuthor != "" {
				parts = append(parts, bAuthor)
			}
			it.Subtitle = strings.Join(parts, " · ")
			it.CoverID = it.BookID
			it.CoverArtID = bCover
		} else {
			it.Title = peTitle
			if it.Title == "" {
				it.Title = "已移除的播客单集"
			}
			it.Subtitle = pTitle
			it.CoverID = it.PodcastID
			it.CoverArtID = pCover
		}
		items = append(items, it)
	}
	return items, total, rows.Err()
}
