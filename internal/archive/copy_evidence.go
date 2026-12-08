package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
)

// VerifiedCopyObservation 是一次实际读出的字节证据和固定登记身份。
// CurrentRegistration 只表示该记录仍与最新登记观察相符，不证明此刻字节健康。
type VerifiedCopyObservation struct {
	Verification
	BindingID           int64  `json:"binding_id"`
	OriginalFileID      int64  `json:"original_file_id"`
	StorageID           int64  `json:"storage_id"`
	ScanID              int64  `json:"scan_id"`
	ObservedKey         string `json:"observed_key"`
	CurrentRegistration bool   `json:"current_registration"`
}

type VerifiedCopyComparison struct {
	Left                     VerifiedCopyObservation `json:"left"`
	Right                    VerifiedCopyObservation `json:"right"`
	Bytes                    string                  `json:"bytes"`
	IdentityObservation      string                  `json:"identity_observation"`
	DeviceObservation        string                  `json:"device_observation"`
	IndependentFaultDomain   string                  `json:"independent_fault_domain"`
	CurrentHealth            string                  `json:"current_health"`
	Confirmable              bool                    `json:"confirmable"`
	DomainDeclarationAllowed bool                    `json:"domain_declaration_allowed"`
	Token                    string                  `json:"token"`
}

// 对照与候选使用完全相同的当前登记条件；不能用历史摘要冒充当前证据。
const verifiedCopyCurrent = `b.ended_at IS NULL AND l.retired_at IS NULL AND b.last_seen_scan=v.scan_id
 AND b.observation_state='observed_unverified' AND s.scan_state='complete'
 AND v.outcome IN ('baseline','match') AND v.byte_length=c.byte_length
 AND NOT EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='running')
 AND NOT EXISTS(SELECT 1 FROM file_verification f WHERE f.binding_id=b.id AND f.outcome='conflict')`

type VerifiedCopyCandidate struct {
	Verification
	RelativePath    string `json:"relative_path"`
	StorageID       int64  `json:"storage_id"`
	SameObservedKey bool   `json:"same_observed_key"`
}

// ListVerifiedCopyCandidates 仅按明确选择的当前校验记录查找同字节候选。
// 每位置保留一条最新适用证据，硬链接仍可见但不表示独立副本。
// 不读取原件、不建立关系；后续必须复用对照及人工确认的当前证据检查。
func (s *Store) ListVerifiedCopyCandidates(ctx context.Context, verificationID, after int64, limit int) ([]VerifiedCopyCandidate, error) {
	if verificationID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	anchor, err := readVerifiedCopyObservation(ctx, tx, verificationID)
	if err != nil {
		return nil, err
	}
	if !anchor.CurrentRegistration {
		return nil, ErrReleaseConflict
	}
	rows, err := tx.QueryContext(ctx, `WITH candidates AS (
 SELECT v.id,b.location_id,b.version_id,v.algorithm,v.digest,v.byte_length,v.observed_at,v.outcome,
 l.relative_path,l.storage_id,c.observed_key=? AS same_observed_key,
 ROW_NUMBER() OVER(PARTITION BY l.id ORDER BY v.id DESC) AS rn
 FROM file_verification v JOIN location_binding b ON b.id=v.binding_id
 JOIN content_version c ON c.id=b.version_id JOIN file_location l ON l.id=b.location_id
 JOIN storage_location s ON s.id=l.storage_id
 WHERE l.id>? AND l.id<>? AND v.algorithm=? AND v.digest=? AND v.byte_length=? AND (`+verifiedCopyCurrent+`)
 )
 SELECT id,location_id,version_id,algorithm,digest,byte_length,observed_at,outcome,relative_path,storage_id,same_observed_key
 FROM candidates WHERE rn=1 ORDER BY location_id LIMIT ?`, anchor.ObservedKey, after, anchor.LocationID, anchor.Algorithm, anchor.Digest, anchor.ByteLength, limit)
	if err != nil {
		return nil, err
	}
	out := make([]VerifiedCopyCandidate, 0)
	for rows.Next() {
		var v VerifiedCopyCandidate
		if err = rows.Scan(&v.ID, &v.LocationID, &v.VersionID, &v.Algorithm, &v.Digest, &v.ByteLength, &v.ObservedAt, &v.Outcome, &v.RelativePath, &v.StorageID, &v.SameObservedKey); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func readVerifiedCopyObservation(ctx context.Context, tx *sql.Tx, verificationID int64) (VerifiedCopyObservation, error) {
	var out VerifiedCopyObservation
	err := tx.QueryRowContext(ctx, `SELECT v.id,b.location_id,b.version_id,v.algorithm,v.digest,v.byte_length,v.observed_at,v.outcome,
 b.id,b.original_file_id,l.storage_id,v.scan_id,c.observed_key,
 `+verifiedCopyCurrent+`
 FROM file_verification v JOIN location_binding b ON b.id=v.binding_id
 JOIN content_version c ON c.id=b.version_id JOIN file_location l ON l.id=b.location_id
 JOIN storage_location s ON s.id=l.storage_id WHERE v.id=?`, verificationID).Scan(&out.ID, &out.LocationID, &out.VersionID, &out.Algorithm, &out.Digest, &out.ByteLength, &out.ObservedAt, &out.Outcome, &out.BindingID, &out.OriginalFileID, &out.StorageID, &out.ScanID, &out.ObservedKey, &out.CurrentRegistration)
	if err != nil {
		return VerifiedCopyObservation{}, err
	}
	if raw, err := hex.DecodeString(out.Digest); err != nil || len(raw) != 32 || out.Algorithm != "sha256" || out.ObservedKey == "" {
		return VerifiedCopyObservation{}, ErrReleaseConflict
	}
	return out, nil
}

// CompareVerifiedCopies 只比较明确选择的两份校验记录，不触发扫描或重复读大文件。
// 等字节、身份观察、设备观察是三个不同事实。根别名/克隆及物理故障域
// 不能由观察键判断；此处始终不认定健康副本，不合并实体，不写入关系。
func (s *Store) CompareVerifiedCopies(ctx context.Context, leftID, rightID int64) (VerifiedCopyComparison, error) {
	if leftID <= 0 || rightID <= 0 || leftID == rightID {
		return VerifiedCopyComparison{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return VerifiedCopyComparison{}, err
	}
	defer tx.Rollback()
	out, err := readVerifiedCopyComparison(ctx, tx, leftID, rightID)
	if err != nil {
		return VerifiedCopyComparison{}, err
	}
	return out, tx.Commit()
}

func readVerifiedCopyComparison(ctx context.Context, tx *sql.Tx, leftID, rightID int64) (VerifiedCopyComparison, error) {
	if leftID <= 0 || rightID <= 0 || leftID == rightID {
		return VerifiedCopyComparison{}, ErrInvalidReleaseData
	}
	left, err := readVerifiedCopyObservation(ctx, tx, leftID)
	if err != nil {
		return VerifiedCopyComparison{}, err
	}
	right, err := readVerifiedCopyObservation(ctx, tx, rightID)
	if err != nil {
		return VerifiedCopyComparison{}, err
	}
	if left.LocationID == right.LocationID {
		return VerifiedCopyComparison{}, ErrInvalidReleaseData
	}
	out := VerifiedCopyComparison{Left: left, Right: right, Bytes: "unknown", IdentityObservation: "unknown", DeviceObservation: "unknown", IndependentFaultDomain: "unknown", CurrentHealth: "not_verified"}
	if left.Outcome != "conflict" && right.Outcome != "conflict" {
		out.Bytes = "different"
		if left.Digest == right.Digest && left.ByteLength == right.ByteLength {
			out.Bytes = "equal_at_verification"
		}
	}
	// 历史观察不充当当前身份；即使当前登记匹配，也不把观测键当全局唯一身份。
	if left.CurrentRegistration && right.CurrentRegistration {
		out.IdentityObservation = "distinct_observed_keys"
		if left.ObservedKey == right.ObservedKey {
			out.IdentityObservation = "same_observed_key"
		}
		out.DeviceObservation = "distinct_observed_devices"
		if deviceKey(left.ObservedKey) == deviceKey(right.ObservedKey) {
			out.DeviceObservation = "same_observed_device"
		}
	}
	out.Confirmable = out.Bytes == "equal_at_verification" && out.IdentityObservation == "distinct_observed_keys" &&
		left.OriginalFileID != right.OriginalFileID && left.CurrentRegistration && right.CurrentRegistration
	// 不同设备观察仅允许人工声明独立故障域，不证明实际物理拓扑。
	out.DomainDeclarationAllowed = out.Confirmable && out.DeviceObservation == "distinct_observed_devices"
	raw, err := json.Marshal(out)
	if err != nil {
		return VerifiedCopyComparison{}, err
	}
	sum := sha256.Sum256(raw)
	out.Token = hex.EncodeToString(sum[:])
	return out, nil
}
