package archive

import (
	"context"
	"database/sql"
	"reflect"
	"slices"
)

// 仅当前只读事务的相邻曲目复用同一完整固定来源读取。
// 一次保留一份授权请求（既有来源上限），不保留错误或跨事务结果。
// 收据、映射、组员、位置唯一性及现场校验仍逐轨执行。
type virtualCUESourceCache struct {
	tx     *sql.Tx
	req    CUEPreviewRequest
	source cuePreviewSource
	valid  bool
}

func readVirtualCUESource(ctx context.Context, tx *sql.Tx, req CUEPreviewRequest, caches ...*virtualCUESourceCache) (cuePreviewSource, error) {
	if err := ctx.Err(); err != nil {
		return cuePreviewSource{}, err
	}
	// Partial receipts have intentionally unverified FILEs that never produce output.
	// Do not use the full-source cache for this distinct authorization contract.
	if len(req.ExcludedAudio) > 0 {
		return readCUEPreviewSourceMode(ctx, tx, req, true)
	}
	if len(caches) == 0 || caches[0] == nil || req.TargetDiscID != 0 {
		return readCUEPreviewSource(ctx, tx, req)
	}
	cache := caches[0]
	if cache.tx != tx {
		*cache = virtualCUESourceCache{tx: tx}
	}
	if cache.valid && reflect.DeepEqual(cache.req, req) {
		return cache.source, nil
	}
	source, err := readCUEPreviewSource(ctx, tx, req)
	if err != nil {
		return source, err
	}
	req.AdditionalAudio = slices.Clone(req.AdditionalAudio)
	cache.req, cache.source, cache.valid = req, source, true
	return source, nil
}
