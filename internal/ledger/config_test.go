package ledger

import (
	"strings"
	"testing"
)

// 缺项必须一次性列出全部缺失变量（反馈风格对齐信封校验 E3）。
func TestLoadConfig_MissingVarsListed(t *testing.T) {
	_, err := LoadConfig(func(string) string { return "" })
	if err == nil {
		t.Fatal("want error for empty env, got nil")
	}
	for _, name := range []string{"LEDGER_DSN", "LEDGER_APP_DSN"} {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("error must mention %s, got: %v", name, err)
		}
	}
}

// 部分缺失也要报全（缺一个时错误里仍提示另一个的存在）。
func TestLoadConfig_PartialMissingStillListed(t *testing.T) {
	_, err := LoadConfig(func(name string) string {
		if name == "LEDGER_DSN" {
			return "dummy-admin-dsn"
		}
		return ""
	})
	if err == nil {
		t.Fatal("want error when LEDGER_APP_DSN missing")
	}
	if !strings.Contains(err.Error(), "LEDGER_APP_DSN") {
		t.Fatalf("error must mention missing var, got: %v", err)
	}
}

// 注入路径正确映射到字段；空白值视为缺失（TrimSpace 语义与信封校验一致）。
func TestLoadConfig_PassthroughAndBlank(t *testing.T) {
	cfg, err := LoadConfig(func(name string) string { return "dsn-for-" + name })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.AdminDSN != "dsn-for-LEDGER_DSN" || cfg.AppDSN != "dsn-for-LEDGER_APP_DSN" {
		t.Fatalf("config not mapped: %+v", cfg)
	}
	if _, err := LoadConfig(func(name string) string { return "   " }); err == nil {
		t.Fatal("blank-only values must be treated as missing")
	}
}
