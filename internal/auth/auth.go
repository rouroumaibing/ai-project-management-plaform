// Package auth 是平台身份认证的单一实现：凭证明文只存在于注入的 secret 文件，
// 数据库只存 token 的 SHA-256；HTTP 面（dashboardd）与 MCP 面（mcpd）共用同一个 Authenticate。
// 设计真源：design.md C7 纪律 3（禁止共享凭据）、plan.md hard gate #7。
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrUnauthorized 表示凭证缺失、错误或用户已禁用。错误细节不外泄，防探测。
var ErrUnauthorized = errors.New("unauthorized: invalid or inactive credential")

// Identity 是认证后得到的调用者身份（可无损映射为 semantic.Caller）。
type Identity struct {
	User     string   `json:"user"`
	Role     string   `json:"role"`
	Projects []string `json:"projects"`
	Groups   []string `json:"groups,omitempty"`
}

type userFile struct {
	UserID   string   `json:"user_id"`
	Role     string   `json:"role"`
	Projects []string `json:"projects"`
	Groups   []string `json:"groups"`
	Token    string   `json:"token"`
	Password string   `json:"password,omitempty"` // 浏览器登录口令；仅在 secret 文件中出现明文
	Active   bool     `json:"active"`
}

// SeedUsers 从 JSON 文件注入用户凭证（启动期执行）：明文 token 只用于计算 hash，
// 立即从内存丢弃；upsert 保证重启幂等。文件本身由部署方以 secret 挂载，不入库。
func SeedUsers(ctx context.Context, pool *pgxpool.Pool, path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("read users file: %w", err)
	}
	var users []userFile
	if err := json.Unmarshal(data, &users); err != nil {
		return 0, fmt.Errorf("parse users file: %w", err)
	}
	if len(users) == 0 {
		return 0, fmt.Errorf("users file %q has no entries", path)
	}
	for _, u := range users {
		switch u.Role {
		case "pm", "dept_lead", "exec":
		default:
			return 0, fmt.Errorf("user %q: invalid role %q", u.UserID, u.Role)
		}
		if strings.TrimSpace(u.UserID) == "" || strings.TrimSpace(u.Token) == "" {
			return 0, fmt.Errorf("user_id and token required (file %s)", path)
		}
		projects, _ := json.Marshal(u.Projects)
		groups, _ := json.Marshal(u.Groups)
		h := sha256.Sum256([]byte(u.Token))
		var pwHash []byte
		if u.Password != "" {
			pwHash, err = HashPassword(u.Password)
			if err != nil {
				return 0, fmt.Errorf("user %q: %w", u.UserID, err)
			}
		}
		if _, err := pool.Exec(ctx, `
			insert into auth_users (user_id, role, projects, groups, token_hash, password_hash, active)
			values ($1, $2, $3::jsonb, $4::jsonb, $5, $6, $7)
			on conflict (user_id) do update set
			  role = excluded.role, projects = excluded.projects,
			  groups = excluded.groups,
			  token_hash = excluded.token_hash, password_hash = excluded.password_hash,
			  active = excluded.active`,
			u.UserID, u.Role, projects, groups, h[:], pwHash, u.Active); err != nil {
			return 0, fmt.Errorf("seed user %q: %w", u.UserID, err)
		}
	}
	return len(users), nil
}

// Authenticate 校验 token 并返回身份；空 token / 未知 token / 禁用用户一律 ErrUnauthorized。
func Authenticate(ctx context.Context, pool *pgxpool.Pool, token string) (Identity, error) {
	if strings.TrimSpace(token) == "" {
		return Identity{}, ErrUnauthorized
	}
	h := sha256.Sum256([]byte(token))
	var id Identity
	var projects, groups []byte
	err := pool.QueryRow(ctx, `
		select user_id, role, projects, groups from auth_users where token_hash = $1 and active`,
		h[:]).Scan(&id.User, &id.Role, &projects, &groups)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %v", ErrUnauthorized, err)
	}
	if err := json.Unmarshal(projects, &id.Projects); err != nil {
		return Identity{}, fmt.Errorf("decode projects for %q: %w", id.User, err)
	}
	if err := json.Unmarshal(groups, &id.Groups); err != nil {
		return Identity{}, fmt.Errorf("decode groups for %q: %w", id.User, err)
	}
	return id, nil
}

// BearerToken 从 Authorization 头提取 token（Bearer 大小写不敏感）。
func BearerToken(r *http.Request) string {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}
