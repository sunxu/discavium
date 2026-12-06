-- 隔离试验专用；未注册为正式迁移。0为保守全局代际，正ID为发行版代际。
CREATE TABLE experiment_projection_revision (
    release_id INTEGER PRIMARY KEY CHECK(release_id>=0),
    revision INTEGER NOT NULL CHECK(typeof(revision)='integer' AND revision>0)
);
INSERT INTO experiment_projection_revision VALUES(0,1);
CREATE TRIGGER experiment_projection_release_insert AFTER INSERT ON release
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_update AFTER UPDATE ON release
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_delete AFTER DELETE ON release
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_disc_insert AFTER INSERT ON disc
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_disc_update AFTER UPDATE ON disc
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_disc_delete AFTER DELETE ON disc
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_track_insert AFTER INSERT ON release_track
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM disc WHERE id=NEW.disc_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_track_update AFTER UPDATE ON release_track
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM disc WHERE id=OLD.disc_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM disc WHERE id=NEW.disc_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_track_delete AFTER DELETE ON release_track
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM disc WHERE id=OLD.disc_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_group_change_insert AFTER INSERT ON release_group_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_group_change_update AFTER UPDATE ON release_group_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_group_change_delete AFTER DELETE ON release_group_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_artist_credit_insert AFTER INSERT ON release_artist_credit
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_artist_credit_update AFTER UPDATE ON release_artist_credit
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_artist_credit_delete AFTER DELETE ON release_artist_credit
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_artist_credit_insert AFTER INSERT ON track_artist_credit
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_artist_credit_update AFTER UPDATE ON track_artist_credit
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_artist_credit_delete AFTER DELETE ON track_artist_credit
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_asset_link_insert AFTER INSERT ON track_asset_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_asset_link_update AFTER UPDATE ON track_asset_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_asset_link_delete AFTER DELETE ON track_asset_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_recording_link_insert AFTER INSERT ON track_recording_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_recording_link_update AFTER UPDATE ON track_recording_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_track_recording_link_delete AFTER DELETE ON track_recording_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_release_link_insert AFTER INSERT ON archive_release_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_release_link_update AFTER UPDATE ON archive_release_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_release_link_delete AFTER DELETE ON archive_release_link
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_change_insert AFTER INSERT ON metadata_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_change_update AFTER UPDATE ON metadata_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_change_delete AFTER DELETE ON metadata_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_mode_change_insert AFTER INSERT ON metadata_mode_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_mode_change_update AFTER UPDATE ON metadata_mode_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(NEW.release_id,(SELECT release_id FROM disc WHERE id=NEW.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_mode_change_delete AFTER DELETE ON metadata_mode_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(OLD.release_id,(SELECT release_id FROM disc WHERE id=OLD.disc_id),(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cover_change_insert AFTER INSERT ON cover_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(NEW.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cover_change_update AFTER UPDATE ON cover_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(OLD.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(NEW.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=NEW.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cover_change_delete AFTER DELETE ON cover_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(coalesce(OLD.release_id,(SELECT d.release_id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE t.id=OLD.track_id)),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_insert AFTER INSERT ON metadata_batch
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_update AFTER UPDATE ON metadata_batch
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_delete AFTER DELETE ON metadata_batch
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_item_insert AFTER INSERT ON metadata_batch_item
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_item_update AFTER UPDATE ON metadata_batch_item
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_item_delete AFTER DELETE ON metadata_batch_item
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_parent_insert AFTER INSERT ON metadata_batch_parent
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_parent_update AFTER UPDATE ON metadata_batch_parent
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM metadata_batch WHERE id=NEW.batch_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_batch_parent_delete AFTER DELETE ON metadata_batch_parent
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM metadata_batch WHERE id=OLD.batch_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cue_confirmation_insert AFTER INSERT ON cue_confirmation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM archive_release_link WHERE id=NEW.archive_release_link_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cue_confirmation_update AFTER UPDATE ON cue_confirmation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM archive_release_link WHERE id=OLD.archive_release_link_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM archive_release_link WHERE id=NEW.archive_release_link_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cue_confirmation_delete AFTER DELETE ON cue_confirmation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT release_id FROM archive_release_link WHERE id=OLD.archive_release_link_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cue_confirmation_track_insert AFTER INSERT ON cue_confirmation_track
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM track_asset_link l JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id WHERE l.id=NEW.track_asset_link_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cue_confirmation_track_update AFTER UPDATE ON cue_confirmation_track
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM track_asset_link l JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id WHERE l.id=OLD.track_asset_link_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM track_asset_link l JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id WHERE l.id=NEW.track_asset_link_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cue_confirmation_track_delete AFTER DELETE ON cue_confirmation_track
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce((SELECT d.release_id FROM track_asset_link l JOIN release_track t ON t.id=l.track_id JOIN disc d ON d.id=t.disc_id WHERE l.id=OLD.track_asset_link_id),0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_release_binding_insert AFTER INSERT ON musicbrainz_release_binding
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_release_binding_update AFTER UPDATE ON musicbrainz_release_binding
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(NEW.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_release_binding_delete AFTER DELETE ON musicbrainz_release_binding
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(OLD.release_id,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_storage_location_insert AFTER INSERT ON storage_location
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_storage_location_update AFTER UPDATE ON storage_location
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_storage_location_delete AFTER DELETE ON storage_location
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_original_file_insert AFTER INSERT ON original_file
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_original_file_update AFTER UPDATE ON original_file
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_original_file_delete AFTER DELETE ON original_file
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_content_version_insert AFTER INSERT ON content_version
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_content_version_update AFTER UPDATE ON content_version
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_content_version_delete AFTER DELETE ON content_version
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_location_insert AFTER INSERT ON file_location
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_location_update AFTER UPDATE ON file_location
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_location_delete AFTER DELETE ON file_location
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_scan_run_insert AFTER INSERT ON scan_run
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_scan_run_update AFTER UPDATE ON scan_run
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_scan_run_delete AFTER DELETE ON scan_run
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_location_binding_insert AFTER INSERT ON location_binding
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_location_binding_update AFTER UPDATE ON location_binding
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_location_binding_delete AFTER DELETE ON location_binding
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_insert AFTER INSERT ON archive
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_update AFTER UPDATE ON archive
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_delete AFTER DELETE ON archive
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_member_insert AFTER INSERT ON archive_member
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_member_update AFTER UPDATE ON archive_member
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_member_delete AFTER DELETE ON archive_member
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_verification_insert AFTER INSERT ON file_verification
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_verification_update AFTER UPDATE ON file_verification
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_verification_delete AFTER DELETE ON file_verification
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_move_insert AFTER INSERT ON file_move
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_move_update AFTER UPDATE ON file_move
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_file_move_delete AFTER DELETE ON file_move
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_storage_rebind_insert AFTER INSERT ON storage_rebind
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_storage_rebind_update AFTER UPDATE ON storage_rebind
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_storage_rebind_delete AFTER DELETE ON storage_rebind
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_artist_insert AFTER INSERT ON artist
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_artist_update AFTER UPDATE ON artist
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_artist_delete AFTER DELETE ON artist
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_group_insert AFTER INSERT ON release_group
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_group_update AFTER UPDATE ON release_group
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_release_group_delete AFTER DELETE ON release_group
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_recording_insert AFTER INSERT ON recording
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_recording_update AFTER UPDATE ON recording
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_recording_delete AFTER DELETE ON recording
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_audio_asset_insert AFTER INSERT ON audio_asset
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_audio_asset_update AFTER UPDATE ON audio_asset
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_audio_asset_delete AFTER DELETE ON audio_asset
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_tag_import_insert AFTER INSERT ON tag_import
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_tag_import_update AFTER UPDATE ON tag_import
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_tag_import_delete AFTER DELETE ON tag_import
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_tag_import_source_insert AFTER INSERT ON tag_import_source
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_tag_import_source_update AFTER UPDATE ON tag_import_source
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_tag_import_source_delete AFTER DELETE ON tag_import_source
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cover_image_insert AFTER INSERT ON cover_image
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cover_image_update AFTER UPDATE ON cover_image
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_cover_image_delete AFTER DELETE ON cover_image
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_collection_change_insert AFTER INSERT ON archive_collection_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_collection_change_update AFTER UPDATE ON archive_collection_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_collection_change_delete AFTER DELETE ON archive_collection_change
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_creation_insert AFTER INSERT ON archive_creation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_creation_update AFTER UPDATE ON archive_creation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_archive_creation_delete AFTER DELETE ON archive_creation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_local_match_confirmation_insert AFTER INSERT ON local_match_confirmation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_local_match_confirmation_update AFTER UPDATE ON local_match_confirmation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_local_match_confirmation_delete AFTER DELETE ON local_match_confirmation
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_import_insert AFTER INSERT ON musicbrainz_import
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_import_update AFTER UPDATE ON musicbrainz_import
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_import_delete AFTER DELETE ON musicbrainz_import
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_created_identity_insert AFTER INSERT ON musicbrainz_created_identity
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_created_identity_update AFTER UPDATE ON musicbrainz_created_identity
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_created_identity_delete AFTER DELETE ON musicbrainz_created_identity
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_field_adoption_insert AFTER INSERT ON musicbrainz_field_adoption
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_field_adoption_update AFTER UPDATE ON musicbrainz_field_adoption
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_musicbrainz_field_adoption_delete AFTER DELETE ON musicbrainz_field_adoption
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_release_batch_insert AFTER INSERT ON metadata_release_batch
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_release_batch_update AFTER UPDATE ON metadata_release_batch
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_release_batch_delete AFTER DELETE ON metadata_release_batch
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_release_batch_member_insert AFTER INSERT ON metadata_release_batch_member
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_release_batch_member_update AFTER UPDATE ON metadata_release_batch_member
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
CREATE TRIGGER experiment_projection_metadata_release_batch_member_delete AFTER DELETE ON metadata_release_batch_member
BEGIN
    INSERT INTO experiment_projection_revision(release_id,revision) VALUES(coalesce(0,0),1)
    ON CONFLICT(release_id) DO UPDATE SET revision=revision+1;
END;
