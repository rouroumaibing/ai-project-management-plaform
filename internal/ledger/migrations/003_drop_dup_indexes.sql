-- 003: 清理 002 历史遗留的重复索引（docs/review-2026-12-05.md H1）。
-- 001 已建立等价的 entities_ext_gin (gin ext) 与 entities_scope_idx (scope_project, entity_type)；
-- 002 曾以不同名字再建两份，纯冗余。旧库升级与新库初始化都走本迁移，IF EXISTS 保证幂等。
DROP INDEX IF EXISTS idx_entities_ext_gin;
DROP INDEX IF EXISTS idx_entities_scope_type;
