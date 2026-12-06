// 浏览器会话：第一方 Web 应用使用 HttpOnly Cookie，不让前端接触 token。
// 设计依据：RFC 10017 §6.1（同源第一方应用用 session authentication），
// RFC 9700（禁止 Password Grant / Implicit，禁止前端长期持有 bearer token）。
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionTTL 是浏览器会话有效期；到期后必须重新登录，不做静默续期。
	SessionTTL = 8 * time.Hour
	sessionCookieName = "aipm_session"
)

// CookieName 在启用 Secure 时使用 __Host- 前缀，防止子域共享与固定攻击。
func CookieName() string {
	if CookieSecure() {
		return "__Host-" + sessionCookieName
	}
	return sessionCookieName
}

// CookieSecure 由部署环境决定：生产 HTTPS 必须置 true；本地 HTTP 冒烟保持 false。
func CookieSecure() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("AIPM_COOKIE_SECURE")), "true")
}

// HashPassword 生成口令哈希；fixture/secret 中的明文口令只在启动期进入内存。
func HashPassword(password string) ([]byte, error) {
	if strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("password required")
	}
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}

// VerifyPassword 校验口令；未设置密码哈希的账号（MCP service token 专用）一律拒绝。
func VerifyPassword(hash []byte, password string) bool {
	if len(hash) == 0 || password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
}

// NewSessionToken 生成 256bit 随机会话凭证；库内只保存其 SHA-256。
func NewSessionToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// CreateSession 新建会话并返回明文凭证与过期时间。
func CreateSession(ctx context.Context, pool *pgxpool.Pool, userID string) (string, time.Time, error) {
	token, err := NewSessionToken()
	if err != nil {
		return "", time.Time{}, err
	}
	h := sha256.Sum256([]byte(token))
	expires := time.Now().UTC().Add(SessionTTL)
	if _, err := pool.Exec(ctx, `
		insert into auth_sessions (token_hash, user_id, expires_at) values ($1, $2, $3)`,
		h[:], userID, expires); err != nil {
		return "", time.Time{}, fmt.Errorf("create session: %w", err)
	}
	return token, expires, nil
}

// AuthenticateSession 用会话凭证换取身份；过期/禁用/未知用户一律 ErrUnauthorized。
func AuthenticateSession(ctx context.Context, pool *pgxpool.Pool, token string) (Identity, error) {
	if strings.TrimSpace(token) == "" {
		return Identity{}, ErrUnauthorized
	}
	h := sha256.Sum256([]byte(token))
	var id Identity
	var projects, groups []byte
	err := pool.QueryRow(ctx, `
		select u.user_id, u.role, u.projects, u.groups
		  from auth_sessions s join auth_users u on u.user_id = s.user_id
		 where s.token_hash = $1 and s.expires_at > now() and u.active`,
		h[:]).Scan(&id.User, &id.Role, &projects, &groups)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %v", ErrUnauthorized, err)
	}
	return decodeIdentity(id, projects, groups)
}

// DeleteSession 退出登录：撤销服务端会话，Cookie 同时清除。
func DeleteSession(ctx context.Context, pool *pgxpool.Pool, token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	h := sha256.Sum256([]byte(token))
	_, err := pool.Exec(ctx, `delete from auth_sessions where token_hash = $1`, h[:])
	return err
}

// SetSessionCookie 下发会话 Cookie：HttpOnly + SameSite=Strict + 生产 Secure。
func SetSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName(), Value: token, Path: "/", MaxAge: int(SessionTTL.Seconds()),
		HttpOnly: true, Secure: CookieSecure(), SameSite: http.SameSiteStrictMode,
	})
}

// ClearSessionCookie 清除会话 Cookie。
func ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName(), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: CookieSecure(), SameSite: http.SameSiteStrictMode,
	})
}

// SessionFromRequest 从 Cookie 读取会话凭证；Bearer 优先由调用方处理。
func SessionFromRequest(r *http.Request) string {
	c, err := r.Cookie(CookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

// AuthenticateSessionRemote 供网关调用 authd 校验会话；网关不直接读会话表。
func AuthenticateSessionRemote(ctx context.Context, client *http.Client, base, token string) (Identity, error) {
	if strings.TrimSpace(token) == "" {
		return Identity{}, ErrUnauthorized
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(base, "/")+"/auth/session", nil)
	if err != nil {
		return Identity{}, fmt.Errorf("session request: %w", err)
	}
	req.AddCookie(&http.Cookie{Name: CookieName(), Value: token})
	resp, err := client.Do(req)
	if err != nil {
		return Identity{}, fmt.Errorf("session verify: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Identity{}, ErrUnauthorized
	}
	var id Identity
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&id); err != nil {
		return Identity{}, fmt.Errorf("decode identity: %w", err)
	}
	return id, nil
}

func decodeIdentity(id Identity, projects, groups []byte) (Identity, error) {
	if err := json.Unmarshal(projects, &id.Projects); err != nil {
		return Identity{}, fmt.Errorf("decode projects: %w", err)
	}
	if err := json.Unmarshal(groups, &id.Groups); err != nil {
		return Identity{}, fmt.Errorf("decode groups: %w", err)
	}
	return id, nil
}
