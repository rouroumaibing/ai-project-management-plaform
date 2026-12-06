package semantic

import (
	"net/http/httptest"
	"testing"
)

// 回归：query 自报 project 只允许在 /render（iframe 兼容），不得成为 API 越权通道。
func TestCallerFromRequest_QueryProjectOnlyOnRender(t *testing.T) {
	api := httptest.NewRequest("GET", "/api/entities?project=project-alpha", nil)
	api.Header.Set(HeaderCallerUser, "u-noscope")
	api.Header.Set(HeaderCallerRole, RolePM)
	if got := CallerFromRequest(api, RolePM); len(got.Projects) != 0 {
		t.Fatalf("API query must not grant scope, got %v", got.Projects)
	}

	render := httptest.NewRequest("GET", "/render?project=project-alpha", nil)
	render.Header.Set(HeaderCallerUser, "u-noscope")
	if got := CallerFromRequest(render, RolePM); len(got.Projects) != 1 || got.Projects[0] != "project-alpha" {
		t.Fatalf("/render query fallback broken: %v", got.Projects)
	}

	// 显式 header 优先，query 不叠加（防双重来源造成范围漂移）。
	api.Header.Set(HeaderCallerProjects, "project-beta")
	if got := CallerFromRequest(api, RolePM); len(got.Projects) != 1 || got.Projects[0] != "project-beta" {
		t.Fatalf("header scope must win: %v", got.Projects)
	}
}

// 伪造组头允许被解析，但只有可信网关注入后才生效；未注册组不会扩大可见范围（由 Query 裁剪）。
func TestCallerFromRequest_GroupsParsed(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/entities", nil)
	r.Header.Set(HeaderCallerGroups, " group-alpha, , group-beta ")
	got := CallerFromRequest(r, RolePM)
	if len(got.Groups) != 2 || got.Groups[0] != "group-alpha" || got.Groups[1] != "group-beta" {
		t.Fatalf("groups parse: %v", got.Groups)
	}
}
