// Package egress 实现「数据不出域」的最小执行门：默认拒绝、允许列表按域名/子域匹配、显式 deny 优先。
// 策略只做字符串规范化与匹配，不发起网络请求；真实 connector 在取数前调用它。
package egress

import (
	"net"
	"strings"
)

// Policy 是出口白名单/黑名单。
type Policy struct {
	allow []string
	deny  []string
}

// New 从逗号分隔清单构造策略；空 allow = 拒绝一切外部主机。
func New(allowCSV, denyCSV string) *Policy {
	return &Policy{allow: split(allowCSV), deny: split(denyCSV)}
}

// FromEnv 从部署环境读取 AIPM_EGRESS_ALLOW / AIPM_EGRESS_DENY。
func FromEnv(getenv func(string) string) *Policy {
	return New(getenv("AIPM_EGRESS_ALLOW"), getenv("AIPM_EGRESS_DENY"))
}

func split(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			out = append(out, strings.TrimPrefix(v, "."))
		}
	}
	return out
}

// AllowsHost 判断主机是否被允许（支持 host:port；空/invalid 输入一律拒绝）。
func (p *Policy) AllowsHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || strings.ContainsAny(host, "/@ ") {
		return false
	}
	host = strings.TrimSuffix(host, ".")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	for _, d := range p.deny {
		if equalOrSub(host, d) {
			return false
		}
	}
	if len(p.allow) == 0 {
		return false
	}
	for _, a := range p.allow {
		if equalOrSub(host, a) {
			return true
		}
	}
	return false
}

// AllowsDomain 与 AllowsHost 同规则，供邮件/表数据源的域校验复用（口径无第二实现）。
func (p *Policy) AllowsDomain(domain string) bool { return p.AllowsHost(domain) }

func equalOrSub(host, base string) bool {
	base = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(base, ".")))
	return base != "" && (host == base || strings.HasSuffix(host, "."+base))
}

// Enabled 表示部署方是否显式配置了出口白名单；未配置时任何外部主机都被拒绝。
func (p *Policy) Enabled() bool { return len(p.allow) > 0 }
