-- 006: 用户组属性（RBAC 粗粒度 + ABAC 细粒度）与默认组→项目映射。
ALTER TABLE auth_users ADD COLUMN IF NOT EXISTS groups jsonb NOT NULL DEFAULT '[]';
INSERT INTO group_projects (grp, project) VALUES ('group-alpha', 'project-alpha')
ON CONFLICT (grp, project) DO NOTHING;
