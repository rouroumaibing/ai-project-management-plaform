package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Anchor 是审计链在库外的只追加锚点：记录当时的链尾 seq/hash/行数，
// 并用「前一锚点哈希 ‖ 本锚点内容」串成第二条链，删改任一文件都能被检出。
// 孵化期落本地目录（design.md B6 ④ 的等效形态）；生产替换为对象存储保留锁即可，
// 锚点格式与校验逻辑不变。
type Anchor struct {
	Seq            int64     `json:"seq"`
	Count          int64     `json:"count"`
	HeadHash       string    `json:"head_hash"`
	PrevAnchorHash string    `json:"prev_anchor_hash"`
	AnchoredAt     time.Time `json:"anchored_at"`
	FileHash       string    `json:"file_hash"`
}

// AnchorVerify 是库外锚定校验结果（OK=false 时 Detail 给出可判定原因）。
type AnchorVerify struct {
	OK        bool
	Detail    string
	LatestSeq int64
	Anchors   int
}

// AnchorChain 校验本链完好后，把当前链尾锚定到 dir。重复调用同一链尾是幂等的。
func (s *Store) AnchorChain(ctx context.Context, dir string) (Anchor, error) {
	rows, err := s.VerifyAuditChain(ctx)
	if err != nil {
		return Anchor{}, err
	}
	for _, r := range rows {
		if !r.PrevOK || !r.HashOK {
			return Anchor{}, fmt.Errorf("audit chain broken at seq %d: refuse to anchor", r.Seq)
		}
	}
	var seq, count int64
	var hash []byte
	if err := s.pool.QueryRow(ctx,
		"select seq, row_hash from audit_chain order by seq desc limit 1").Scan(&seq, &hash); err != nil {
		return Anchor{}, fmt.Errorf("chain head: %w", err)
	}
	if err := s.pool.QueryRow(ctx, "select count(*) from audit_chain").Scan(&count); err != nil {
		return Anchor{}, fmt.Errorf("chain count: %w", err)
	}
	return writeAnchor(dir, Anchor{
		Seq: seq, Count: count, HeadHash: hex.EncodeToString(hash), AnchoredAt: time.Now().UTC(),
	})
}

// VerifyAnchor 校验：①每个锚点文件未被改（内容哈希链）；②最新锚点与当前 DB 链尾一致。
func (s *Store) VerifyAnchor(ctx context.Context, dir string) (AnchorVerify, error) {
	all, err := readAnchors(dir)
	if err != nil {
		return AnchorVerify{}, err
	}
	if len(all) == 0 {
		return AnchorVerify{Detail: "no anchors in " + dir}, nil
	}
	for i, a := range all {
		h, err := anchorHash(a)
		if err != nil {
			return AnchorVerify{}, err
		}
		if h != a.FileHash {
			return AnchorVerify{Detail: fmt.Sprintf("anchor %d file hash mismatch (tampered)", a.Seq)}, nil
		}
		wantPrev := ""
		if i > 0 {
			wantPrev = all[i-1].FileHash
		}
		if a.PrevAnchorHash != wantPrev {
			return AnchorVerify{Detail: fmt.Sprintf("anchor %d prev hash mismatch (deleted/reordered)", a.Seq)}, nil
		}
	}
	latest := all[len(all)-1]
	var seq, count int64
	var hash []byte
	if err := s.pool.QueryRow(ctx,
		"select seq, row_hash from audit_chain order by seq desc limit 1").Scan(&seq, &hash); err != nil {
		return AnchorVerify{}, fmt.Errorf("chain head: %w", err)
	}
	if err := s.pool.QueryRow(ctx, "select count(*) from audit_chain").Scan(&count); err != nil {
		return AnchorVerify{}, fmt.Errorf("chain count: %w", err)
	}
	if latest.Seq != seq || latest.Count != count || !strings.EqualFold(latest.HeadHash, hex.EncodeToString(hash)) {
		return AnchorVerify{Detail: fmt.Sprintf(
			"anchor head (%d/%d/%s) differs from db head (%d/%d/%s)",
			latest.Seq, latest.Count, latest.HeadHash, seq, count, hex.EncodeToString(hash)),
			LatestSeq: latest.Seq, Anchors: len(all)}, nil
	}
	return AnchorVerify{OK: true, Detail: "anchor chain matches db chain", LatestSeq: seq, Anchors: len(all)}, nil
}

func writeAnchor(dir string, a Anchor) (Anchor, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Anchor{}, fmt.Errorf("anchor dir: %w", err)
	}
	all, err := readAnchors(dir)
	if err != nil {
		return Anchor{}, err
	}
	if len(all) > 0 {
		last := all[len(all)-1]
		if last.Seq == a.Seq {
			return last, nil // 幂等：链尾未前进，不重复写文件
		}
		a.PrevAnchorHash = last.FileHash
	}
	a.AnchoredAt = a.AnchoredAt.Truncate(time.Second)
	h, err := anchorHash(a) // FileHash 置空后计算
	if err != nil {
		return Anchor{}, err
	}
	a.FileHash = h
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return Anchor{}, err
	}
	path := filepath.Join(dir, fmt.Sprintf("%020d.json", a.Seq))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return Anchor{}, fmt.Errorf("create anchor: %w", err)
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return Anchor{}, fmt.Errorf("write anchor: %w", err)
	}
	if err := f.Close(); err != nil {
		return Anchor{}, err
	}
	return a, nil
}

// anchorHash 对除 FileHash 之外的内容做确定性哈希（FileHash 先置空，避免自引用）。
func anchorHash(a Anchor) (string, error) {
	cp := a
	cp.FileHash = ""
	b, err := json.Marshal(cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func readAnchors(dir string) ([]Anchor, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read anchor dir: %w", err)
	}
	type item struct {
		seq  int64
		path string
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		seq, err := strconv.ParseInt(strings.TrimSuffix(e.Name(), ".json"), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("bad anchor filename %q: %w", e.Name(), err)
		}
		items = append(items, item{seq, filepath.Join(dir, e.Name())})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].seq < items[j].seq })
	var out []Anchor
	for _, it := range items {
		data, err := os.ReadFile(it.path)
		if err != nil {
			return nil, fmt.Errorf("read anchor %d: %w", it.seq, err)
		}
		var a Anchor
		if err := json.Unmarshal(data, &a); err != nil {
			return nil, fmt.Errorf("parse anchor %d: %w", it.seq, err)
		}
		if a.Seq != it.seq {
			return nil, fmt.Errorf("anchor %s: seq mismatch %d", it.path, a.Seq)
		}
		out = append(out, a)
	}
	return out, nil
}
