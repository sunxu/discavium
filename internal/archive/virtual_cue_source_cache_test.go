package archive

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestVirtualCUESourceCache(t *testing.T) {
	ctx := t.Context()
	s, req, _, _, _, _ := cueAuthorizedFixture(t, cue.EncodingUTF8)
	req.TargetDiscID = 0
	var cache virtualCUESourceCache
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	check(t, err)
	defer tx.Rollback()
	first, err := readVirtualCUESource(ctx, tx, req, &cache)
	check(t, err)
	second, err := readVirtualCUESource(ctx, tx, req, &cache)
	check(t, err)
	if !cache.valid || !reflect.DeepEqual(first, second) || first.detail.Metadata != second.detail.Metadata {
		t.Fatal("同事务固定来源未复用")
	}
	bad := req
	bad.Audio.MemberID += 100000
	if _, err := readVirtualCUESource(ctx, tx, bad, &cache); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("不同授权请求误命中", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := readVirtualCUESource(cancelled, tx, req, &cache); !errors.Is(err, context.Canceled) {
		t.Fatal("缓存绕过取消", err)
	}
	check(t, tx.Commit())
	check(t, s.EndMember(ctx, req.ArchiveID, req.Audio.MemberID))
	next, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	check(t, err)
	defer next.Rollback()
	if _, err := readVirtualCUESource(ctx, next, req, &cache); !errors.Is(err, ErrReleaseConflict) || cache.valid {
		t.Fatal("跨事务复用失效授权", err)
	}
	t.Log("VIRTUAL_CUE_SOURCE_CACHE_PASS same_transaction=true exact_request=true cancellation=true revoked_next_transaction=true")
}
