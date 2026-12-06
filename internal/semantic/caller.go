package semantic

import (
	"net/http"
	"strings"
)

// 调用者身份头的单点定义（docs/api.md 契约；v0 显式注入，DEC 假设 D1）。
const (
	HeaderCallerUser     = "X-Caller-User"
	HeaderCallerRole     = "X-Caller-Role"
	HeaderCallerProjects = "X-Caller-Projects"
	HeaderCallerGroups   = "X-Caller-Groups"
)

// CallerFromRequest 从 HTTP 请求提取调用者身份。header 为准；
// query 的 project 仅作 /render 兼容补充（iframe 无法携带自定义头），header 已给项目时不叠加。
// 缺省角色由调用方传入，服务侧一律传最小权限 RolePM；白名单为空 = 零可见项目。
func CallerFromRequest(r *http.Request, defaultRole string) Caller {
	role := r.Header.Get(HeaderCallerRole)
	if role == "" {
		role = defaultRole
	}
	var projects []string
	if raw := r.Header.Get(HeaderCallerProjects); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			if p = strings.TrimSpace(p); p != "" {
				projects = append(projects, p)
			}
		}
	}
	// query 的 project 仅用于 /render 的 iframe 兼容；绝不能用于 /api/*，
	// 否则无白名单用户可用 ?project= 自报范围绕过 PM 项目裁剪（smoke 实测过的越权面）。
	if len(projects) == 0 && r.URL.Path == "/render" {
		if p := r.URL.Query().Get("project"); p != "" {
			projects = append(projects, p)
		}
	}
	var groups []string
	if raw := r.Header.Get(HeaderCallerGroups); raw != "" {
		for _, g := range strings.Split(raw, ",") {
			if g = strings.TrimSpace(g); g != "" {
				groups = append(groups, g)
			}
		}
	}
	return Caller{
		User:     r.Header.Get(HeaderCallerUser),
		Role:     role,
		Projects: projects,
		Groups:   groups,
	}
}
