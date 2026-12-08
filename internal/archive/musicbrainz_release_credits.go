package archive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func creditReviewText(values []ArtistCredit) *string {
	parts := make([]string, 0, len(values))
	for i, value := range values {
		parts = append(parts, fmt.Sprintf("%d. %s [Artist #%d] 连接语 %q", i+1, value.CreditedName, value.ArtistID, value.JoinPhrase))
	}
	text := strings.Join(parts, "；")
	return &text
}

// 仅使用已有精确 Artist 身份，不以同名推断，不创建新 Artist。
func previewMusicBrainzCredits(ctx context.Context, tx *sql.Tx, kind string, id int64, source []musicbrainz.Credit) (MusicBrainzFieldDifference, error) {
	row := MusicBrainzFieldDifference{Field: "release_credits"}
	if kind == "track" {
		row.Field, row.TrackID = "track_credits:"+strconv.FormatInt(id, 10), id
	}
	_, _, key, err := creditTarget(kind)
	if err != nil {
		return row, err
	}
	state, current, err := readBatchCreditState(ctx, tx, kind, id)
	if err != nil {
		return row, err
	}
	row.CreditState, row.Managed = state, creditReviewText(creditValues(current))
	row.Mode, err = readMetadataMode(ctx, tx, key, id, "credits")
	if err != nil {
		return row, err
	}
	_, row.ModeHistoryID, err = latestBatchHistoryFor(ctx, tx, key, id, "credits")
	if err != nil {
		return row, err
	}
	if len(source) == 0 || !completeImportCredits(source) {
		row.State = "incomplete_credits"
		return row, nil
	}
	for _, v := range current {
		if v.Role != nil {
			row.State = "local_role_present"
			return row, nil
		}
	}
	values := make([]ArtistCredit, 0, len(source))
	for _, credit := range source {
		var id int64
		err = tx.QueryRowContext(ctx, "SELECT artist_id FROM external_identity WHERE namespace='musicbrainz' AND object_type='artist' AND external_id=? AND ended_at IS NULL", credit.Artist.ID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			row.State = "artist_unmapped"
			return row, nil
		}
		if err != nil {
			return row, err
		}
		values = append(values, ArtistCredit{ArtistID: id, CreditedName: *credit.Name, JoinPhrase: *credit.JoinPhrase})
	}
	if !validCreditList(values) {
		row.State = "unsupported"
		return row, nil
	}
	row.SourceCredits, row.SourceValue = values, creditReviewText(values)
	if equalCredits(creditValues(current), values) {
		row.State, row.Selectable = "equal", row.Mode != "default"
	} else {
		row.State, row.Selectable = "different", true
	}
	return row, nil
}

func adoptMusicBrainzCredits(ctx context.Context, tx *sql.Tx, kind string, targetID int64, values []ArtistCredit, requestKey, stamp string) ([]int64, error) {
	if len(values) == 0 || !validCreditList(values) {
		return nil, ErrInvalidReleaseData
	}
	parent, table, key, err := creditTarget(kind)
	if err != nil {
		return nil, err
	}
	// 明确选择完整列表，先结束活动行，再新增本次来源历史，不覆写旧行。
	if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET ended_at=? WHERE "+key+"=? AND ended_at IS NULL", stamp, targetID); err != nil {
		return nil, err
	}
	if err := setCreditsTx(ctx, tx, targetID, values, parent, table, key); err != nil {
		return nil, err
	}
	if err := setMetadataModeTx(ctx, tx, key, targetID, "credits", "default"); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(values))
	for i := range values {
		var id int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM "+table+" WHERE "+key+"=? AND position=? AND ended_at IS NULL", targetID, i+1).Scan(&id); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET external_request_key=? WHERE id=?", requestKey, id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}
