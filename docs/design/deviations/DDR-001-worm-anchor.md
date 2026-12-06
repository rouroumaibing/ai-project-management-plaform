# DDR-001：WORM 库外锚定从「无实现」到「本地目录锚定」

- **状态**：closed（仅限本地目录形态；生产对象存储保留锁见 DDR-006）
- **偏离的设计**：`design.md` B6 第③层 / `plan.md` 硬 gate #6 / `m1-ledger.md` §3：哈希锚定定期同步到库外只追加存储（对象存储保留锁）。
- **实际**：`internal/ledger/anchor.go` 用文件哈希链 + `O_EXCL` + `0444` 写库外锚点；`cmd/anchorctl -anchor/-verify` 写入与校验；`scripts/smoke.sh` 有真实进程锚定断言。dev 主库 seq 806 因 WORM 篡改探针断链，锚定必须拒绝，测试/冒烟改用独立 database。
- **影响**：审计链在库内有哈希链、库外有可比对的锚点；高权限篡改库内全链可被检出。本地目录不等于对象存储保留锁。
- **处置**：用户 2026-12-06 裁决「补实现」，已落地；`plan.md` gate #6 判定 PASS（生产形态遗留 DDR-006）。
- **证据**：`TestAnchor_MatchesDBAndIdempotent`、`TestAnchor_DetectsDBHeadChange`、`TestAnchor_DetectsFileTamper`、`TestTamperDetected_ByHashChain`、`TestWorm_AppRoleDeniedUpdateDelete`；`scripts/verify-gates.sh` #6。
- **推翻条件**：若对象存储保留锁上线，本单关闭并新开 ADR 记录形态升级；若本地目录被误用于生产，重新 open。
