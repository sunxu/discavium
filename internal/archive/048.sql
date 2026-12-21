-- 扫描对符号链接及非常规文件逐文件记录异常，不静默丢弃；观察记录不可修改或删除。
CREATE TABLE scan_anomaly (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	scan_id INTEGER NOT NULL REFERENCES scan_run(id),
	relative_path TEXT NOT NULL,
	reason TEXT NOT NULL CHECK(reason IN ('symlink','irregular_file')),
	observed_at TEXT NOT NULL
);
CREATE INDEX ix_scan_anomaly_scan ON scan_anomaly(scan_id,id);
CREATE TRIGGER scan_anomaly_fixed BEFORE UPDATE ON scan_anomaly
BEGIN SELECT RAISE(ABORT,'scan anomaly record immutable'); END;
CREATE TRIGGER scan_anomaly_keep BEFORE DELETE ON scan_anomaly
BEGIN SELECT RAISE(ABORT,'scan anomaly record'); END;