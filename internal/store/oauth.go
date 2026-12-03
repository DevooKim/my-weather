package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// OAuthClient는 동적 등록한 MCP 클라이언트다.
type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    int64
}

// CreateOAuthClient는 클라이언트를 저장한다. 전체 수가 max 이상이면 ErrConflict.
func (d *DB) CreateOAuthClient(ctx context.Context, c OAuthClient, max int, now time.Time) error {
	uris, err := json.Marshal(c.RedirectURIs)
	if err != nil {
		return err
	}
	res, err := d.W.ExecContext(ctx, `
		INSERT INTO oauth_client (id, name, redirect_uris, created_at)
		SELECT ?,?,?,? WHERE (SELECT count(*) FROM oauth_client) < ?`,
		c.ID, c.Name, string(uris), now.Unix(), max)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

// OAuthClientByID는 클라이언트 하나다. 없으면 ErrNotFound.
func (d *DB) OAuthClientByID(ctx context.Context, id string) (OAuthClient, error) {
	var c OAuthClient
	var uris string
	err := d.R.QueryRowContext(ctx, `SELECT id, name, redirect_uris, created_at FROM oauth_client WHERE id=?`, id).
		Scan(&c.ID, &c.Name, &uris, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal([]byte(uris), &c.RedirectURIs)
}

// OAuthTokens는 연결 하나의 토큰 해시와 만료다.
type OAuthTokens struct {
	AccessHash     []byte
	AccessExpires  time.Time
	RefreshHash    []byte
	RefreshExpires time.Time
}

// OAuthGrant는 사용자가 허용한 연결 한 줄이다.
type OAuthGrant struct {
	ID         int64
	ClientID   string
	ClientName string
	UserID     int64
	Role       string
	CreatedAt  int64
	LastUsedAt int64
}

// CreateOAuthGrant는 연결을 만든다.
func (d *DB) CreateOAuthGrant(ctx context.Context, clientID string, userID int64, t OAuthTokens, now time.Time) error {
	_, err := d.W.ExecContext(ctx, `
		INSERT INTO oauth_grant (client_id, user_id, access_hash, access_expires_at, refresh_hash, refresh_expires_at, created_at, last_used_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		clientID, userID, t.AccessHash, t.AccessExpires.Unix(), t.RefreshHash, t.RefreshExpires.Unix(), now.Unix(), now.Unix())
	return err
}

// OAuthGrantByAccess는 만료되지 않은 액세스 토큰의 연결이다. 없으면 ErrNotFound.
func (d *DB) OAuthGrantByAccess(ctx context.Context, h []byte, now time.Time) (OAuthGrant, error) {
	var g OAuthGrant
	err := d.R.QueryRowContext(ctx, `
		SELECT g.id, g.client_id, g.user_id, u.role, g.created_at, g.last_used_at
		FROM oauth_grant g JOIN app_user u ON u.id=g.user_id
		WHERE g.access_hash=? AND g.access_expires_at>?`, h, now.Unix()).
		Scan(&g.ID, &g.ClientID, &g.UserID, &g.Role, &g.CreatedAt, &g.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return g, ErrNotFound
	}
	return g, err
}

// TouchOAuthGrant는 마지막 사용 시각을 적는다.
func (d *DB) TouchOAuthGrant(ctx context.Context, id int64, now time.Time) error {
	_, err := d.W.ExecContext(ctx, `UPDATE oauth_grant SET last_used_at=? WHERE id=?`, now.Unix(), id)
	return err
}

// RotateOAuthGrant는 리프레시 토큰을 한 번 쓰고 새 토큰 한 쌍으로 바꾼다.
// 토큰이 없거나 만료됐거나 다른 클라이언트 것이면 ErrNotFound.
func (d *DB) RotateOAuthGrant(ctx context.Context, clientID string, oldRefresh []byte, t OAuthTokens, now time.Time) error {
	res, err := d.W.ExecContext(ctx, `
		UPDATE oauth_grant SET access_hash=?, access_expires_at=?, refresh_hash=?, refresh_expires_at=?, last_used_at=?
		WHERE refresh_hash=? AND client_id=? AND refresh_expires_at>?`,
		t.AccessHash, t.AccessExpires.Unix(), t.RefreshHash, t.RefreshExpires.Unix(), now.Unix(), oldRefresh, clientID, now.Unix())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

// OAuthGrants는 사용자의 살아 있는 연결 목록이다(최근에 만든 순).
func (d *DB) OAuthGrants(ctx context.Context, userID int64, now time.Time) ([]OAuthGrant, error) {
	rows, err := d.R.QueryContext(ctx, `
		SELECT g.id, g.client_id, c.name, g.user_id, g.created_at, g.last_used_at
		FROM oauth_grant g JOIN oauth_client c ON c.id=g.client_id
		WHERE g.user_id=? AND g.refresh_expires_at>? ORDER BY g.id DESC`, userID, now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OAuthGrant
	for rows.Next() {
		var g OAuthGrant
		if err := rows.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.UserID, &g.CreatedAt, &g.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// DeleteOAuthGrant는 사용자의 연결 하나를 끊는다. 없으면 ErrNotFound.
func (d *DB) DeleteOAuthGrant(ctx context.Context, userID, id int64) error {
	res, err := d.W.ExecContext(ctx, `DELETE FROM oauth_grant WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

// CleanupOAuth는 리프레시 토큰까지 만료된 연결과, 연결 없이 일주일 지난 클라이언트를 지운다.
func (d *DB) CleanupOAuth(ctx context.Context, now time.Time) (grants, clients int64, err error) {
	res, err := d.W.ExecContext(ctx, `DELETE FROM oauth_grant WHERE refresh_expires_at<=?`, now.Unix())
	if err != nil {
		return 0, 0, err
	}
	grants, _ = res.RowsAffected()
	res, err = d.W.ExecContext(ctx, `
		DELETE FROM oauth_client WHERE created_at<? AND NOT EXISTS (SELECT 1 FROM oauth_grant g WHERE g.client_id=oauth_client.id)`,
		now.Add(-7*24*time.Hour).Unix())
	if err != nil {
		return grants, 0, err
	}
	clients, _ = res.RowsAffected()
	return grants, clients, nil
}
