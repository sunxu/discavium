-- 精确身份的历史按发行及确认凭据读取；不建立来源专用绑定表。
CREATE INDEX external_identity_release_history ON external_identity(namespace,release_id,operation,id);
