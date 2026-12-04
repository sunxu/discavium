-- 有序署名的批次仅引用已确认历史 ID 及修订号，不复制署名当前业务值。
ALTER TABLE metadata_batch_item ADD COLUMN before_credits_json TEXT;
ALTER TABLE metadata_batch_item ADD COLUMN after_credits_json TEXT;
ALTER TABLE metadata_batch_item ADD COLUMN restore_credits_json TEXT;
