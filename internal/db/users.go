package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"nas-audiobook-hub/internal/crypto"
)

var (
	ErrUserNotFound    = errors.New("用户不存在")
	ErrUserExists      = errors.New("用户名已存在")
	ErrInvalidUsername = errors.New("用户名长度需为 2-32 位，仅支持字母、数字、点、下划线和短横线")
	ErrLastActiveAdmin = errors.New("系统至少需要保留一个启用状态的管理员账号")
)

var validUsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{2,32}$`)

const userSelectCols = `id, username, display_name, password_enc, is_admin, is_disabled, policy_json, token_version, last_login_at, last_active_at, created_at, updated_at`

const userActivityThrottleSec = 60

// CreateUserInput defines parameters for creating a new user account.
type CreateUserInput struct {
	Username    string
	DisplayName string
	Password    string
	IsAdmin     bool
	IsDisabled  bool
	Policy      *UserPolicy
}

// UpdateUserPatch defines optional fields for updating an existing user account.
type UpdateUserPatch struct {
	DisplayName *string
	IsAdmin     *bool
	IsDisabled  *bool
	Policy      *UserPolicy
}

// ValidateUsername trims and validates a username against allowed characters and length.
func ValidateUsername(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if !validUsernamePattern.MatchString(u) {
		return "", ErrInvalidUsername
	}
	return u, nil
}

func decodeUserPolicy(raw string, isAdmin bool) UserPolicy {
	def := DefaultUserPolicy(isAdmin)
	if strings.TrimSpace(raw) == "" {
		return def
	}
	var p UserPolicy
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return def
	}
	if isAdmin {
		p.AllowAudiobooks = true
		p.AllowPodcasts = true
		p.AllowManagePodcast = true
		p.AllowAI = true
	}
	return p
}

func normalizePolicyForRole(p UserPolicy, isAdmin bool) UserPolicy {
	if isAdmin {
		p.AllowAudiobooks = true
		p.AllowPodcasts = true
		p.AllowManagePodcast = true
		p.AllowAI = true
	}
	return p
}

func scanUser(scanner interface{ Scan(dest ...any) error }) (User, error) {
	var u User
	var isAdmin, isDisabled int
	var policyRaw string
	err := scanner.Scan(
		&u.ID,
		&u.Username,
		&u.DisplayName,
		&u.PasswordEnc,
		&isAdmin,
		&isDisabled,
		&policyRaw,
		&u.TokenVersion,
		&u.LastLoginAt,
		&u.LastActiveAt,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		return User{}, err
	}
	u.IsAdmin = isAdmin == 1
	u.IsDisabled = isDisabled == 1
	if u.TokenVersion <= 0 {
		u.TokenVersion = 1
	}
	u.Policy = decodeUserPolicy(policyRaw, u.IsAdmin)
	if strings.TrimSpace(u.DisplayName) == "" {
		u.DisplayName = u.Username
	}
	if u.UpdatedAt == 0 {
		u.UpdatedAt = u.CreatedAt
	}
	return u, nil
}

func (s *Store) cacheUser(u User) {
	s.cacheMu.Lock()
	if s.userCache == nil {
		s.userCache = make(map[string]User)
	}
	s.userCache[u.Username] = u
	s.cacheMu.Unlock()
}

func (s *Store) invalidateUserCache(username string) {
	s.cacheMu.Lock()
	delete(s.userCache, username)
	s.cacheMu.Unlock()
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	s.cacheMu.RLock()
	if u, ok := s.userCache[username]; ok {
		s.cacheMu.RUnlock()
		uCopy := u
		return &uCopy, nil
	}
	s.cacheMu.RUnlock()

	row := s.reader().QueryRowContext(ctx,
		`SELECT `+userSelectCols+` FROM users WHERE username = ?`, username,
	)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.cacheUser(u)
	uCopy := u
	return &uCopy, nil
}

func (s *Store) GetUserByID(ctx context.Context, id string) (*User, error) {
	row := s.reader().QueryRowContext(ctx,
		`SELECT `+userSelectCols+` FROM users WHERE id = ?`, id,
	)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.cacheUser(u)
	uCopy := u
	return &uCopy, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.reader().QueryContext(ctx,
		`SELECT `+userSelectCols+` FROM users ORDER BY is_admin DESC, created_at ASC, username ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) ListPublicLoginUsers(ctx context.Context) ([]PublicUser, error) {
	users, err := s.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PublicUser, 0, len(users))
	for _, u := range users {
		if u.IsDisabled || u.Policy.HideFromLogin {
			continue
		}
		display := strings.TrimSpace(u.DisplayName)
		if display == "" {
			display = u.Username
		}
		out = append(out, PublicUser{
			ID:          u.ID,
			Username:    u.Username,
			DisplayName: display,
			IsAdmin:     u.IsAdmin,
		})
	}
	return out, nil
}

func (s *Store) CreateUser(ctx context.Context, input CreateUserInput) (*User, error) {
	username, err := ValidateUsername(input.Username)
	if err != nil {
		return nil, err
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = username
	}
	policy := DefaultUserPolicy(input.IsAdmin)
	if input.Policy != nil {
		policy = normalizePolicyForRole(*input.Policy, input.IsAdmin)
	}
	policyJSON, err := json.Marshal(policy)
	if err != nil {
		return nil, err
	}
	encPass, err := crypto.Encrypt(s.key, input.Password)
	if err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	id := "user-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	isAdminInt := 0
	if input.IsAdmin {
		isAdminInt = 1
	}
	isDisabledInt := 0
	if input.IsDisabled {
		isDisabledInt = 1
	}

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE LOWER(username) = LOWER(?)`, username).Scan(&exists); err != nil {
		return nil, err
	}
	if exists > 0 {
		return nil, ErrUserExists
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO users (
			id, username, display_name, password_enc, is_admin, is_disabled,
			policy_json, token_version, last_login_at, last_active_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, 0, ?, ?)`,
		id, username, displayName, encPass, isAdminInt, isDisabledInt, string(policyJSON), now, now,
	)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	u := User{
		ID:           id,
		Username:     username,
		DisplayName:  displayName,
		PasswordEnc:  encPass,
		IsAdmin:      input.IsAdmin,
		IsDisabled:   input.IsDisabled,
		Policy:       policy,
		TokenVersion: 1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.cacheUser(u)
	return &u, nil
}

func countActiveAdminsTx(ctx context.Context, tx *sql.Tx) (int, error) {
	var cnt int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_admin = 1 AND is_disabled = 0`).Scan(&cnt)
	return cnt, err
}

func (s *Store) UpdateUser(ctx context.Context, id string, patch UpdateUserPatch) (*User, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `SELECT `+userSelectCols+` FROM users WHERE id = ?`, id)
	cur, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}

	next := cur
	if patch.DisplayName != nil {
		d := strings.TrimSpace(*patch.DisplayName)
		if d == "" {
			d = cur.Username
		}
		next.DisplayName = d
	}
	if patch.IsAdmin != nil {
		next.IsAdmin = *patch.IsAdmin
	}
	if patch.IsDisabled != nil {
		next.IsDisabled = *patch.IsDisabled
	}
	if patch.Policy != nil {
		next.Policy = normalizePolicyForRole(*patch.Policy, next.IsAdmin)
	} else {
		next.Policy = normalizePolicyForRole(cur.Policy, next.IsAdmin)
	}

	wasActiveAdmin := cur.IsAdmin && !cur.IsDisabled
	isActiveAdmin := next.IsAdmin && !next.IsDisabled
	if wasActiveAdmin && !isActiveAdmin {
		cnt, err := countActiveAdminsTx(ctx, tx)
		if err != nil {
			return nil, err
		}
		if cnt <= 1 {
			return nil, ErrLastActiveAdmin
		}
	}

	if next.IsDisabled {
		next.TokenVersion = cur.TokenVersion + 1
	}

	policyJSON, err := json.Marshal(next.Policy)
	if err != nil {
		return nil, err
	}
	isAdminInt := 0
	if next.IsAdmin {
		isAdminInt = 1
	}
	isDisabledInt := 0
	if next.IsDisabled {
		isDisabledInt = 1
	}
	now := time.Now().Unix()
	next.UpdatedAt = now

	_, err = tx.ExecContext(ctx, `
		UPDATE users
		SET display_name = ?, is_admin = ?, is_disabled = ?, policy_json = ?, token_version = ?, updated_at = ?
		WHERE id = ?`,
		next.DisplayName, isAdminInt, isDisabledInt, string(policyJSON), next.TokenVersion, now, id,
	)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.cacheUser(next)
	return &next, nil
}

func (s *Store) UpdateUserDisplayName(ctx context.Context, id, displayName string) (*User, error) {
	return s.UpdateUser(ctx, id, UpdateUserPatch{DisplayName: &displayName})
}

func (s *Store) DecryptUserPassword(u *User) (string, error) {
	return crypto.Decrypt(s.key, u.PasswordEnc)
}

func (s *Store) UpdateUserPassword(ctx context.Context, username, newPassword string) error {
	enc, err := crypto.Encrypt(s.key, newPassword)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	res, err := s.writer.ExecContext(ctx,
		`UPDATE users SET password_enc = ?, token_version = token_version + 1, updated_at = ? WHERE username = ?`,
		enc, now, username,
	)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrUserNotFound
	}
	s.invalidateUserCache(username)
	return nil
}

func (s *Store) ResetUserPassword(ctx context.Context, id, newPassword string) (*User, error) {
	enc, err := crypto.Encrypt(s.key, newPassword)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `SELECT `+userSelectCols+` FROM users WHERE id = ?`, id)
	cur, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	cur.PasswordEnc = enc
	cur.TokenVersion++
	cur.UpdatedAt = now
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET password_enc = ?, token_version = ?, updated_at = ? WHERE id = ?`,
		enc, cur.TokenVersion, now, id,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.cacheUser(cur)
	return &cur, nil
}

func (s *Store) RevokeUserTokens(ctx context.Context, id string) (*User, error) {
	now := time.Now().Unix()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `SELECT `+userSelectCols+` FROM users WHERE id = ?`, id)
	cur, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	cur.TokenVersion++
	cur.UpdatedAt = now
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET token_version = ?, updated_at = ? WHERE id = ?`,
		cur.TokenVersion, now, id,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.cacheUser(cur)
	return &cur, nil
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `SELECT `+userSelectCols+` FROM users WHERE id = ?`, id)
	cur, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}
	if cur.IsAdmin && !cur.IsDisabled {
		cnt, err := countActiveAdminsTx(ctx, tx)
		if err != nil {
			return err
		}
		if cnt <= 1 {
			return ErrLastActiveAdmin
		}
	}

	cleanupStmts := []string{
		`DELETE FROM playback_progress WHERE username = ?`,
		`DELETE FROM episode_played WHERE username = ?`,
		`DELETE FROM bookmarks WHERE username = ?`,
		`DELETE FROM podcast_progress WHERE username = ?`,
		`DELETE FROM listening_events WHERE username = ?`,
		`DELETE FROM podcast_queues WHERE username = ?`,
	}
	for _, stmt := range cleanupStmts {
		if _, err := tx.ExecContext(ctx, stmt, cur.Username); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.invalidateUserCache(cur.Username)
	return nil
}

func (s *Store) TouchUserLogin(ctx context.Context, id string, ts int64) error {
	if ts <= 0 {
		ts = time.Now().Unix()
	}
	var username string
	err := s.writer.QueryRowContext(ctx,
		`UPDATE users SET last_login_at = ?, last_active_at = ? WHERE id = ? RETURNING username`,
		ts, ts, id,
	).Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}
	s.cacheMu.Lock()
	if u, ok := s.userCache[username]; ok {
		u.LastLoginAt = ts
		u.LastActiveAt = ts
		s.userCache[username] = u
	}
	s.cacheMu.Unlock()
	return nil
}

// TouchUserActivity updates last_active_at with throttling to avoid contending on SQLite's single writer.
func (s *Store) TouchUserActivity(ctx context.Context, username string, ts int64) error {
	if ts <= 0 {
		ts = time.Now().Unix()
	}
	s.cacheMu.RLock()
	cached, ok := s.userCache[username]
	s.cacheMu.RUnlock()
	if ok && ts-cached.LastActiveAt < userActivityThrottleSec {
		return nil
	}
	if _, err := s.writer.ExecContext(ctx,
		`UPDATE users SET last_active_at = ? WHERE username = ? AND last_active_at < ?`,
		ts, username, ts-userActivityThrottleSec+1,
	); err != nil {
		return err
	}
	s.cacheMu.Lock()
	if u, exists := s.userCache[username]; exists && ts > u.LastActiveAt {
		u.LastActiveAt = ts
		s.userCache[username] = u
	}
	s.cacheMu.Unlock()
	return nil
}
