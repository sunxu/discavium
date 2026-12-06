package archive

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEBindingQueryEquivalence(t *testing.T) {
	ctx := t.Context()
	store, req, _, _, _, _ := cueAuthorizedFixture(t, cue.EncodingUTF8)
	req.TargetDiscID = 0
	tx, err := store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	check(t, err)
	defer tx.Rollback()
	got, err := readCUEPreviewSource(ctx, tx, req)
	check(t, err)
	for i, binding := range []CUEBinding{req.CUE, req.Audio} {
		var allowed bool
		q := `SELECT EXISTS(SELECT 1 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id
 WHERE m.archive_id=? AND m.id=? AND v.id=? AND m.ended_at IS NULL AND NOT ` + versionConflicted("v.id") + ")"
		check(t, tx.QueryRowContext(ctx, q, req.ArchiveID, binding.MemberID, binding.VersionID).Scan(&allowed))
		if !allowed {
			t.Fatal("旧授权查询不接受有效来源")
		}
		obs, err := readVerifySource(tx.QueryRowContext(ctx, verifyQuery, binding.LocationID))
		check(t, err)
		if i == 0 && obs != got.cue || i == 1 && obs != got.audio {
			t.Fatal("固定观察变化")
		}
		if i == 1 {
			detail, err := readVersionDetail(ctx, tx, binding.VersionID)
			check(t, err)
			if !reflect.DeepEqual(detail, got.detail) {
				t.Fatal("版本资料变化")
			}
		}
	}
	for _, change := range []func(*CUEPreviewRequest){
		func(r *CUEPreviewRequest) { r.ArchiveID += 100000 },
		func(r *CUEPreviewRequest) { r.Audio.MemberID += 100000 },
		func(r *CUEPreviewRequest) { r.Audio.LocationID += 100000 },
		func(r *CUEPreviewRequest) { r.Audio.VersionID += 100000 },
	} {
		bad := req
		change(&bad)
		if _, err := readCUEPreviewSource(ctx, tx, bad); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("错误固定来源未拒绝", err)
		}
	}
	check(t, tx.Commit())
	check(t, store.EndMember(ctx, req.ArchiveID, req.Audio.MemberID))
	next, err := store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	check(t, err)
	defer next.Rollback()
	if _, err := readCUEPreviewSource(ctx, next, req); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("撤销授权后未拒绝", err)
	}
	t.Log("CUE_BINDING_QUERY_PASS exact_observation=true detail=true wrong_identity_rejected=true revoked=true")
}
