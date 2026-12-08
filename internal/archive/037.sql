-- 人工确认固定的两份字节校验证据；不合并文件、档案，不保存可推导的健康状态。
CREATE TABLE copy_confirmation (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    request_key TEXT NOT NULL UNIQUE,
    left_verification_id INTEGER NOT NULL REFERENCES file_verification(id),
    right_verification_id INTEGER NOT NULL REFERENCES file_verification(id),
    preview_json TEXT NOT NULL CHECK(json_valid(preview_json) AND length(preview_json)<=65536),
    domain_note TEXT NOT NULL DEFAULT '' CHECK(length(domain_note)<=1024),
    confirmed_at TEXT NOT NULL,
    ended_at TEXT,
    CHECK(left_verification_id<right_verification_id),
    UNIQUE(left_verification_id,right_verification_id)
);
CREATE TRIGGER copy_confirmation_scope BEFORE INSERT ON copy_confirmation
WHEN NOT EXISTS (
    SELECT 1 FROM file_verification a JOIN file_verification b
    JOIN location_binding al ON al.id=a.binding_id JOIN location_binding bl ON bl.id=b.binding_id
    JOIN content_version av ON av.id=al.version_id JOIN content_version bv ON bv.id=bl.version_id
    WHERE a.id=NEW.left_verification_id AND b.id=NEW.right_verification_id
    AND a.algorithm='sha256' AND b.algorithm=a.algorithm AND a.digest=b.digest AND a.byte_length=b.byte_length
    AND a.outcome IN ('baseline','match') AND b.outcome IN ('baseline','match')
    AND al.location_id<>bl.location_id AND al.original_file_id<>bl.original_file_id AND av.observed_key<>bv.observed_key
    AND json_extract(NEW.preview_json,'$.confirmable')=1
    AND min(json_extract(NEW.preview_json,'$.left.id'),json_extract(NEW.preview_json,'$.right.id'))=a.id
    AND max(json_extract(NEW.preview_json,'$.left.id'),json_extract(NEW.preview_json,'$.right.id'))=b.id
    AND (NEW.domain_note='' OR json_extract(NEW.preview_json,'$.domain_declaration_allowed')=1)
)
BEGIN
    SELECT RAISE(ABORT,'copy confirmation scope mismatch');
END;
CREATE TRIGGER copy_confirmation_fixed BEFORE UPDATE OF request_key,left_verification_id,right_verification_id,preview_json,domain_note,confirmed_at ON copy_confirmation
BEGIN
    SELECT RAISE(ABORT,'copy confirmation immutable');
END;
CREATE TRIGGER copy_confirmation_no_reactivate BEFORE UPDATE OF ended_at ON copy_confirmation
WHEN OLD.ended_at IS NOT NULL OR NEW.ended_at IS NULL
BEGIN
    SELECT RAISE(ABORT,'copy confirmation history immutable');
END;
CREATE TRIGGER copy_confirmation_no_delete BEFORE DELETE ON copy_confirmation
BEGIN
    SELECT RAISE(ABORT,'copy confirmation history immutable');
END;
