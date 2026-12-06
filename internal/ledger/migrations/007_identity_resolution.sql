-- 007: 身份冲突人工裁决不改写历史行；只记一个裁决指针，ResolveOwner 优先采用。
ALTER TABLE identity_map ADD COLUMN IF NOT EXISTS resolved_user_ref text;
