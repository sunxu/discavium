package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// 批量选择仅使用所属发行版已确认的图片历史；不是再次采用原始音频标签。
// 保留实际原图来源及独立的选择引用，不读原件、不复制图片字节。
func batchCoverSelection(ctx context.Context, tx *sql.Tx, releaseID int64, input MetadataBatchRequest) (CoverChange, error) {
	if input.Operation != "set" {
		return CoverChange{Mode: input.Operation}, nil
	}
	var id int64
	if err := json.Unmarshal(input.Value, &id); err != nil || id <= 0 {
		return CoverChange{}, ErrInvalidReleaseData
	}
	v, err := scanCoverChange(tx.QueryRowContext(ctx, coverQuery("release_id")+" AND c.id=?", releaseID, id))
	if errors.Is(err, sql.ErrNoRows) || err == nil && v.Mode != "selected" {
		return CoverChange{}, ErrReleaseConflict
	}
	if err != nil {
		return CoverChange{}, err
	}
	v.ID, v.ChangedAt, v.RestoredFromID = 0, "", nil
	v.SelectedFromID = &id
	return v, nil
}

func previewBatchCover(ctx context.Context, tx *sql.Tx, track ReleaseTrack, releaseID int64, parent, proposed CoverChange) (MetadataBatchItem, error) {
	item := MetadataBatchItem{TrackID: track.ID, DiscID: track.DiscID}
	current, err := currentCover(ctx, tx, "track_id", track.ID)
	if err != nil {
		return item, err
	}
	if sameCover(current, proposed) {
		proposed = current
	}
	before := projectCover("track", track.ID, releaseID, current, parent)
	after := projectCover("track", track.ID, releaseID, proposed, parent)
	item.CoverBefore, item.CoverAfter = &before, &after
	return item, nil
}

func coverHistoryRef(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

func confirmBatchCover(ctx context.Context, tx *sql.Tx, batchID int64, item MetadataBatchItem) error {
	if item.CoverBefore == nil || item.CoverAfter == nil {
		return ErrReleaseConflict
	}
	current, err := currentCover(ctx, tx, "track_id", item.TrackID)
	if err != nil {
		return err
	}
	if current.ID != item.CoverBefore.Current.ID {
		return ErrReleaseConflict
	}
	if err = appendCoverChange(ctx, tx, "track_id", item.TrackID, item.CoverAfter.Current); err != nil {
		return err
	}
	after, err := currentCover(ctx, tx, "track_id", item.TrackID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO metadata_batch_item(batch_id,track_id,before_cover_id,after_cover_id) VALUES(?,?,?,?)", batchID, item.TrackID, coverHistoryRef(current.ID), coverHistoryRef(after.ID))
	return err
}

func restoreBatchCover(ctx context.Context, tx *sql.Tx, batchID int64, item MetadataBatchResultItem) error {
	v := CoverChange{Mode: "default"}
	if item.BeforeCoverID != nil {
		var err error
		v, err = scanCoverChange(tx.QueryRowContext(ctx, coverQuery("track_id")+" AND c.id=?", item.TrackID, *item.BeforeCoverID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrReleaseConflict
		}
		if err != nil {
			return err
		}
		v.RestoredFromID = item.BeforeCoverID
	}
	if err := appendCoverChange(ctx, tx, "track_id", item.TrackID, v); err != nil {
		return err
	}
	current, err := currentCover(ctx, tx, "track_id", item.TrackID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE metadata_batch_item SET restore_cover_id=? WHERE batch_id=? AND track_id=?", coverHistoryRef(current.ID), batchID, item.TrackID)
	return err
}
