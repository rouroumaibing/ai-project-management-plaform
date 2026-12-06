package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// 本文件收敛 M2 全量能力：SPI 四问、游标续传、身份冲突裁决、邮件 metadata connector。
// 原则：横切由 Syncer 承担，插件只提供可验证的四问；个人邮箱默认拒绝（红线 #8）。

// FullSource 是 SPI 四问：拉取（FetchAll）/ schema（Fields）/ 健康（Health）/ ACL（ACL）。
// 旧 Source 保留兼容；Syncer 通过类型断言使用四问，插件可增量演进。
type FullSource interface {
	Source
	Health(ctx context.Context) error
	ACL(ctx context.Context) ([]string, error)
}

// Health 检查 fixture 可读（真实来源应改为远端探活）。
func (f *FixtureSource) Health(ctx context.Context) error {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return fmt.Errorf("health read %s: %w", f.path, err)
	}
	var ff fixtureFile
	if err := json.Unmarshal(data, &ff); err != nil {
		return fmt.Errorf("health parse %s: %w", f.path, err)
	}
	return nil
}

// ACL 返回 fixture 记录中出现的 scope_project 集合；无法映射的记录由 Syncer 默认拒绝。
func (f *FixtureSource) ACL(ctx context.Context) ([]string, error) {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return nil, err
	}
	var ff fixtureFile
	if err := json.Unmarshal(data, &ff); err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, r := range ff.Records {
		if strings.TrimSpace(r.ScopeProject) != "" && r.ScopeProject != "__unmapped__" {
			set[r.ScopeProject] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

// ResolveIdentity 人工裁决身份冲突：为 alias 选定 userRef，保留其它来源原值并写审计。
func (s *Syncer) ResolveIdentity(ctx context.Context, actor, alias, userRef, reason string) error {
	if strings.TrimSpace(alias) == "" || strings.TrimSpace(userRef) == "" || strings.TrimSpace(reason) == "" {
		return fmt.Errorf("alias, userRef and reason required")
	}
	return s.store.ResolveIdentityConflict(ctx, alias, userRef, actor, reason)
}

// SyncWithCursor 是断点续传入口：先读取持久化游标，再同步并保存新游标。
func (s *Syncer) SyncWithCursor(ctx context.Context, actor, displayName string) (*SyncSummary, error) {
	if _, ok, err := s.store.LoadCursor(ctx, displayName); err != nil {
		return nil, err
	} else if ok {
		// 游标只作可观测记录：fetch 仍由来源决定；真实来源应把 cursor 传入 FetchFrom。
		_ = s.store.AppendAuditEvent(ctx, actor, "connector_cursor_loaded", "", fmt.Sprintf(`{"source":%q}`, displayName))
	}
	sum, err := s.SyncNow(ctx, actor, displayName)
	if err != nil {
		return nil, err
	}
	if err := s.store.SaveCursor(ctx, displayName, fmt.Sprint(s.now().UnixNano())); err != nil {
		return sum, err
	}
	return sum, nil
}

// MailSource 是红线 #8 下的邮件 connector：只读 headers、仅项目共享域、默认不启用。
// connectord 只有显式设置 AIPM_MAIL_METADATA=true 且提供允许域时才挂载。
type MailSource struct {
	path    string
	allowed map[string]bool
}

var personalDomains = map[string]bool{
	"gmail.com": true, "qq.com": true, "163.com": true, "outlook.com": true, "hotmail.com": true, "foxmail.com": true,
}

// NewMailSource 构造；任何个人域直接拒绝（fail-closed），无允许域返回错误。
func NewMailSource(path string, domains []string) (*MailSource, error) {
	m := &MailSource{path: path, allowed: map[string]bool{}}
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || personalDomains[d] {
			return nil, fmt.Errorf("personal or empty email domain not allowed: %q", d)
		}
		m.allowed[d] = true
	}
	if len(m.allowed) == 0 {
		return nil, fmt.Errorf("no project-shared email domain configured")
	}
	return m, nil
}

func (m *MailSource) Name() string        { return "mail-metadata" }
func (m *MailSource) DisplayName() string { return "mail-metadata" }
func (m *MailSource) Fields() []string    { return []string{"subject", "from_domain", "date", "project"} }

func (m *MailSource) Health(ctx context.Context) error {
	if _, err := os.ReadFile(m.path); err != nil {
		return err
	}
	return nil
}

func (m *MailSource) ACL(ctx context.Context) ([]string, error) {
	recs, err := m.FetchAll(ctx)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, r := range recs {
		set[r.ScopeProject] = true
	}
	var out []string
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

// FetchAll 只读 JSON 中的 headers（subject/from/date/project），不读取正文。
func (m *MailSource) FetchAll(ctx context.Context) ([]Record, error) {
	data, err := os.ReadFile(m.path)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		From    string `json:"from"`
		Subject string `json:"subject"`
		Date    string `json:"date"`
		Project string `json:"project"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	var out []Record
	for _, r := range rows {
		parts := strings.Split(r.From, "@")
		if len(parts) != 2 || !m.allowed[strings.ToLower(parts[1])] {
			return nil, fmt.Errorf("email domain not in project-shared allowlist: %q", r.From)
		}
		out = append(out, Record{
			SourceRef: r.Date + "|" + r.Subject, EntityType: "issue",
			Title: r.Subject, Status: "open", OwnerAlias: parts[0],
			ScopeProject: r.Project,
			Ext:          map[string]any{"from_domain": parts[1], "metadata_only": true},
		})
	}
	return out, nil
}

// MailEnabled 从环境读取开关；默认 false（不挂邮件 connector）。
func MailEnabled() bool { return os.Getenv("AIPM_MAIL_METADATA") == "true" }

// MailAllowedDomains 从环境读取项目共享域清单。
func MailAllowedDomains() []string {
	var out []string
	for _, d := range strings.Split(os.Getenv("AIPM_MAIL_ALLOWED_DOMAINS"), ",") {
		if d = strings.TrimSpace(d); d != "" {
			out = append(out, d)
		}
	}
	return out
}

// SyncDeadline 是 connector 失联报警阈值（红线 #3）；默认 5 分钟。
func SyncDeadline() time.Duration {
	raw := os.Getenv("AIPM_SYNC_DEADLINE")
	if raw == "" {
		return 5 * time.Minute
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 5 * time.Minute
	}
	return d
}
