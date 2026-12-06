-- 虚拟投影的事务化失效基础。暂不启用任何持久计划读取快路径。
-- 全局代际保守覆盖来源和未证明范围；发行代际只影响对应发行版。
-- 无外键的发行代际保留已删除身份的历史代际，防止显式ID复用命中旧记录。
CREATE TABLE virtual_projection_epoch (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    generation INTEGER NOT NULL CHECK(typeof(generation)='integer' AND generation>0)
);
INSERT INTO virtual_projection_epoch VALUES(1,1);
CREATE TABLE virtual_projection_release (
    release_id INTEGER PRIMARY KEY CHECK(release_id>0),
    generation INTEGER NOT NULL CHECK(typeof(generation)='integer' AND generation>0)
);
-- 跨发行批次头只记录编组/幂等/恢复凭据；实际输出变化由所属实体及成员覆盖。
-- 迁移历史、派生属性、挂载预留、代际自身不参与业务失效。

CREATE TRIGGER virtual_projection_storage_location_insert AFTER INSERT ON storage_location
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_storage_location_update AFTER UPDATE ON storage_location
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_storage_location_delete AFTER DELETE ON storage_location
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_original_file_insert AFTER INSERT ON original_file
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_original_file_update AFTER UPDATE ON original_file
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_original_file_delete AFTER DELETE ON original_file
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_content_version_insert AFTER INSERT ON content_version
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_content_version_update AFTER UPDATE ON content_version
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_content_version_delete AFTER DELETE ON content_version
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_location_insert AFTER INSERT ON file_location
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_location_update AFTER UPDATE ON file_location
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_location_delete AFTER DELETE ON file_location
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_scan_run_insert AFTER INSERT ON scan_run
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_scan_run_update AFTER UPDATE ON scan_run
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_scan_run_delete AFTER DELETE ON scan_run
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_location_binding_insert AFTER INSERT ON location_binding
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_location_binding_update AFTER UPDATE ON location_binding
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_location_binding_delete AFTER DELETE ON location_binding
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_insert AFTER INSERT ON archive
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_update AFTER UPDATE ON archive
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_delete AFTER DELETE ON archive
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_member_insert AFTER INSERT ON archive_member
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_member_update AFTER UPDATE ON archive_member
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_member_delete AFTER DELETE ON archive_member
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_verification_insert AFTER INSERT ON file_verification
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_verification_update AFTER UPDATE ON file_verification
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_verification_delete AFTER DELETE ON file_verification
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_move_insert AFTER INSERT ON file_move
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_move_update AFTER UPDATE ON file_move
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_file_move_delete AFTER DELETE ON file_move
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_storage_rebind_insert AFTER INSERT ON storage_rebind
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_storage_rebind_update AFTER UPDATE ON storage_rebind
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_storage_rebind_delete AFTER DELETE ON storage_rebind
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_artist_insert AFTER INSERT ON artist
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_artist_update AFTER UPDATE ON artist
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_artist_delete AFTER DELETE ON artist
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_release_group_insert AFTER INSERT ON release_group
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_release_group_update AFTER UPDATE ON release_group
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_release_group_delete AFTER DELETE ON release_group
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_recording_insert AFTER INSERT ON recording
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_recording_update AFTER UPDATE ON recording
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_recording_delete AFTER DELETE ON recording
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_release_link_insert AFTER INSERT ON archive_release_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_release_link_update AFTER UPDATE ON archive_release_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_release_link_delete AFTER DELETE ON archive_release_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_audio_asset_insert AFTER INSERT ON audio_asset
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_audio_asset_update AFTER UPDATE ON audio_asset
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_audio_asset_delete AFTER DELETE ON audio_asset
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_track_asset_link_insert AFTER INSERT ON track_asset_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_track_asset_link_update AFTER UPDATE ON track_asset_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_track_asset_link_delete AFTER DELETE ON track_asset_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_track_recording_link_insert AFTER INSERT ON track_recording_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_track_recording_link_update AFTER UPDATE ON track_recording_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_track_recording_link_delete AFTER DELETE ON track_recording_link
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cover_image_insert AFTER INSERT ON cover_image
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cover_image_update AFTER UPDATE ON cover_image
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cover_image_delete AFTER DELETE ON cover_image
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_collection_change_insert AFTER INSERT ON archive_collection_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_collection_change_update AFTER UPDATE ON archive_collection_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_collection_change_delete AFTER DELETE ON archive_collection_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_creation_insert AFTER INSERT ON archive_creation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_creation_update AFTER UPDATE ON archive_creation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_archive_creation_delete AFTER DELETE ON archive_creation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_local_match_confirmation_insert AFTER INSERT ON local_match_confirmation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_local_match_confirmation_update AFTER UPDATE ON local_match_confirmation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_local_match_confirmation_delete AFTER DELETE ON local_match_confirmation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_created_identity_insert AFTER INSERT ON musicbrainz_created_identity
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_created_identity_update AFTER UPDATE ON musicbrainz_created_identity
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_created_identity_delete AFTER DELETE ON musicbrainz_created_identity
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cue_confirmation_insert AFTER INSERT ON cue_confirmation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cue_confirmation_update AFTER UPDATE ON cue_confirmation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cue_confirmation_delete AFTER DELETE ON cue_confirmation
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cue_confirmation_track_insert AFTER INSERT ON cue_confirmation_track
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cue_confirmation_track_update AFTER UPDATE ON cue_confirmation_track
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_cue_confirmation_track_delete AFTER DELETE ON cue_confirmation_track
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1;
END;

CREATE TRIGGER virtual_projection_release_insert AFTER INSERT ON release
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.id),1 WHERE (NEW.id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_update AFTER UPDATE ON release
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.id),1 WHERE (OLD.id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.id),1 WHERE (NEW.id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_delete AFTER DELETE ON release
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.id),1 WHERE (OLD.id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_disc_insert AFTER INSERT ON disc
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_disc_update AFTER UPDATE ON disc
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_disc_delete AFTER DELETE ON disc
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_track_insert AFTER INSERT ON release_track
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM disc WHERE id=NEW.disc_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM disc WHERE id=NEW.disc_id)),1 WHERE ((SELECT release_id FROM disc WHERE id=NEW.disc_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_track_update AFTER UPDATE ON release_track
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM disc WHERE id=OLD.disc_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM disc WHERE id=OLD.disc_id)),1 WHERE ((SELECT release_id FROM disc WHERE id=OLD.disc_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM disc WHERE id=NEW.disc_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM disc WHERE id=NEW.disc_id)),1 WHERE ((SELECT release_id FROM disc WHERE id=NEW.disc_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_track_delete AFTER DELETE ON release_track
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM disc WHERE id=OLD.disc_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM disc WHERE id=OLD.disc_id)),1 WHERE ((SELECT release_id FROM disc WHERE id=OLD.disc_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_group_change_insert AFTER INSERT ON release_group_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_group_change_update AFTER UPDATE ON release_group_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_group_change_delete AFTER DELETE ON release_group_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_artist_credit_insert AFTER INSERT ON release_artist_credit
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_artist_credit_update AFTER UPDATE ON release_artist_credit
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_release_artist_credit_delete AFTER DELETE ON release_artist_credit
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_track_artist_credit_insert AFTER INSERT ON track_artist_credit
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),1 WHERE ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_track_artist_credit_update AFTER UPDATE ON track_artist_credit
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),1 WHERE ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),1 WHERE ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_track_artist_credit_delete AFTER DELETE ON track_artist_credit
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),1 WHERE ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_change_insert AFTER INSERT ON metadata_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))),1 WHERE (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_change_update AFTER UPDATE ON metadata_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))),1 WHERE (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))),1 WHERE (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_change_delete AFTER DELETE ON metadata_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))),1 WHERE (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_mode_change_insert AFTER INSERT ON metadata_mode_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))),1 WHERE (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_mode_change_update AFTER UPDATE ON metadata_mode_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))),1 WHERE (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))),1 WHERE (coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_mode_change_delete AFTER DELETE ON metadata_mode_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))),1 WHERE (coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_cover_change_insert AFTER INSERT ON cover_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(NEW.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(NEW.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))),1 WHERE (coalesce(NEW.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_cover_change_update AFTER UPDATE ON cover_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(OLD.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(OLD.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))),1 WHERE (coalesce(OLD.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(NEW.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(NEW.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))),1 WHERE (coalesce(NEW.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_cover_change_delete AFTER DELETE ON cover_change
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (coalesce(OLD.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (coalesce(OLD.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))),1 WHERE (coalesce(OLD.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id))) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_insert AFTER INSERT ON metadata_batch
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_update AFTER UPDATE ON metadata_batch
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_delete AFTER DELETE ON metadata_batch
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_item_insert AFTER INSERT ON metadata_batch_item
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_item_update AFTER UPDATE ON metadata_batch_item
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_item_delete AFTER DELETE ON metadata_batch_item
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_parent_insert AFTER INSERT ON metadata_batch_parent
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_parent_update AFTER UPDATE ON metadata_batch_parent
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_batch_parent_delete AFTER DELETE ON metadata_batch_parent
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_tag_import_insert AFTER INSERT ON tag_import
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_tag_import_update AFTER UPDATE ON tag_import
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_tag_import_delete AFTER DELETE ON tag_import
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_tag_import_source_insert AFTER INSERT ON tag_import_source
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),1 WHERE ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_tag_import_source_update AFTER UPDATE ON tag_import_source
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),1 WHERE ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),1 WHERE ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_tag_import_source_delete AFTER DELETE ON tag_import_source
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),1 WHERE ((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_import_insert AFTER INSERT ON musicbrainz_import
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_import_update AFTER UPDATE ON musicbrainz_import
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_import_delete AFTER DELETE ON musicbrainz_import
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_field_adoption_insert AFTER INSERT ON musicbrainz_field_adoption
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_field_adoption_update AFTER UPDATE ON musicbrainz_field_adoption
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_field_adoption_delete AFTER DELETE ON musicbrainz_field_adoption
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_release_binding_insert AFTER INSERT ON musicbrainz_release_binding
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_release_binding_update AFTER UPDATE ON musicbrainz_release_binding
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (NEW.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (NEW.release_id),1 WHERE (NEW.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_musicbrainz_release_binding_delete AFTER DELETE ON musicbrainz_release_binding
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND (OLD.release_id) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT (OLD.release_id),1 WHERE (OLD.release_id) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_release_batch_member_insert AFTER INSERT ON metadata_release_batch_member
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_release_batch_member_update AFTER UPDATE ON metadata_release_batch_member
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;

CREATE TRIGGER virtual_projection_metadata_release_batch_member_delete AFTER DELETE ON metadata_release_batch_member
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NULL;
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)),1 WHERE ((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id)) IS NOT NULL
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;
