package archive

import (
	"context"
	"database/sql"

	"github.com/sunxu/discavium/internal/externalid"
)

// 请求键在所有外部来源与操作间唯一；重复输入由各确认业务核查摘要及目标。
func readExternalConfirmation(ctx context.Context, tx *sql.Tx, namespace, operation, key string) (int64, string, string, error) {
	var releaseID int64
	var source, kind, hash, receipt string
	err := tx.QueryRowContext(ctx, "SELECT namespace,operation,release_id,request_hash,receipt_json FROM external_confirmation WHERE request_key=?", key).Scan(&source, &kind, &releaseID, &hash, &receipt)
	if err != nil {
		return 0, "", "", err
	}
	if source != namespace || kind != operation {
		return 0, "", "", ErrReleaseConflict
	}
	return releaseID, hash, receipt, nil
}

// 当前只授权 MusicBrainz CC0 核心资料持久采用。Discogs 合成解析不产生正式写入授权。
// 数据库支持有限异构身份，但任何新增来源写入必须另行完成许可和网络边界验收。
func insertExternalConfirmation(ctx context.Context, tx *sql.Tx, namespace, operation, key, hash, externalID string, releaseID int64, receipt, stamp string) (int64, error) {
	if namespace != string(externalid.MusicBrainz) || !(externalid.Key{Namespace: externalid.Namespace(namespace), ObjectType: externalid.Release, ExternalID: externalID}).Valid() ||
		(operation != "import" && operation != "bind" && operation != "adopt") {
		return 0, ErrInvalidReleaseData
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO external_confirmation(request_key,request_hash,namespace,operation,external_release_id,release_id,license,receipt_json,confirmed_at) VALUES(?,?,?,?,?,?,'CC0-1.0',?,?)", key, hash, namespace, operation, externalID, releaseID, receipt, stamp)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}
