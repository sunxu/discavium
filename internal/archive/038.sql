-- 仅供 Schema 38 独立新空库初始化；不开放既有库迁移。
-- 发行版本资料归 release 所有，不改变音源、曲目或虚拟输出。
ALTER TABLE release ADD COLUMN region TEXT;
ALTER TABLE release ADD COLUMN barcode TEXT;
ALTER TABLE release ADD COLUMN medium TEXT;
