CREATE TABLE file_move (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    source_verification_id INTEGER NOT NULL REFERENCES file_verification(id),
    target_verification_id INTEGER NOT NULL REFERENCES file_verification(id),
    source_binding_id INTEGER NOT NULL UNIQUE REFERENCES location_binding(id),
    target_binding_id INTEGER NOT NULL UNIQUE REFERENCES location_binding(id),
    new_binding_id INTEGER NOT NULL UNIQUE REFERENCES location_binding(id),
    confirmed_at TEXT NOT NULL,
    CHECK(source_binding_id<>target_binding_id AND source_binding_id<>new_binding_id AND target_binding_id<>new_binding_id)
);
