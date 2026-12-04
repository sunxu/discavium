-- 单库单挂载点的持久安全栅栏；异常退出不得自动清除。
CREATE TABLE virtual_mount_reservation (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    path TEXT NOT NULL,
    token TEXT NOT NULL,
    base_key TEXT NOT NULL,
    absent INTEGER NOT NULL CHECK(absent IN (0,1))
);
