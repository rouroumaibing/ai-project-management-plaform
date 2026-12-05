package ledger

import "encoding/json"

// Ext 高频字段的单点定义（docs/api.md「ext 结构化投影」）。
// Ext 保留 map[string]any 以吸收来源特有字段（B1），但跨包读取的高频键必须走这些常量/访问器。
const (
	ExtSeverity   = "severity"
	ExtKind       = "kind"
	ExtEvidence   = "evidence"
	ExtMitigation = "mitigation"
	ExtSubjectRef = "subject_refs"
)

// Evidence 是矛盾信号的双来源结构化投影：只记字段与两侧原值，不存自由文本结论（P8）。
type Evidence struct {
	Field   string `json:"field"`
	SourceA string `json:"source_a"`
	ValueA  any    `json:"value_a"`
	SourceB string `json:"source_b"`
	ValueB  any    `json:"value_b"`
}

// SeverityOf 读 ext.severity；非字符串值按空处理（JSONB 来源不可信，不 panic）。
func SeverityOf(ext map[string]any) string {
	s, _ := ext[ExtSeverity].(string)
	return s
}

// KindOf 读 ext.kind（信号类型：contradiction/staleness/process_fact）。
func KindOf(ext map[string]any) string {
	s, _ := ext[ExtKind].(string)
	return s
}

// EvidenceOf 读 ext.evidence，兼容进程内 []Evidence 与 JSONB 反序列化后的 []any。
func EvidenceOf(ext map[string]any) []Evidence {
	switch v := ext[ExtEvidence].(type) {
	case []Evidence:
		return v
	case []any:
		b, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		var out []Evidence
		if err := json.Unmarshal(b, &out); err != nil {
			return nil
		}
		return out
	default:
		return nil
	}
}
