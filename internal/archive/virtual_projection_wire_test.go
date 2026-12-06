package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"reflect"
	"testing"
)

// 复用现有真实冻结快照夹具；生产路径尚不读写投影。
func checkFrozenProjectionRoundtrip(t *testing.T, s *Store, v *VirtualSnapshot) {
	t.Helper()
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS test_frozen_projection_payload(path TEXT PRIMARY KEY, payload BLOB NOT NULL, digest BLOB NOT NULL)")
	check(t, err)
	_, err = s.db.ExecContext(ctx, "DELETE FROM test_frozen_projection_payload")
	check(t, err)
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	var total int
	for p, e := range v.entries {
		raw, digest, err := encodeFrozenProjection(e, s.virtualConfig.Naming)
		check(t, err)
		if bytes.Contains(raw, []byte("\"body\"")) || bytes.Contains(raw, []byte("\"receipt_json\"")) {
			t.Fatal("不应保存原件正文或收据")
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO test_frozen_projection_payload VALUES(?,?,?)", p, raw, digest[:])
		check(t, err)
		total += len(raw)
	}
	check(t, tx.Commit())
	reopened, err := OpenConfigured(ctx, s.dataDir, s.virtualConfig)
	check(t, err)
	defer reopened.Close()
	rows, err := reopened.db.QueryContext(ctx, "SELECT path,payload,digest FROM test_frozen_projection_payload ORDER BY path")
	check(t, err)
	defer rows.Close()
	entries := make(map[string]frozenVirtualTrack)
	for rows.Next() {
		var p string
		var raw, hash []byte
		check(t, rows.Scan(&p, &raw, &hash))
		if len(hash) != 32 {
			t.Fatal("摘要长度")
		}
		var digest [32]byte
		copy(digest[:], hash)
		got, err := decodeFrozenProjection(raw, digest, s.virtualConfig.Naming)
		check(t, err)
		expected := v.entries[p]
		expected.file.CursorID = 0
		if !reflect.DeepEqual(got, expected) {
			t.Fatal("冻结字段往返不一致", p)
		}
		corrupt := bytes.Clone(raw)
		corrupt[len(corrupt)/2] ^= 1
		if _, err := decodeFrozenProjection(corrupt, digest, s.virtualConfig.Naming); err == nil {
			t.Fatal("损坏记录被接受")
		}
		other := "title-only"
		if s.virtualConfig.Naming == other {
			other = "number-title"
		}
		if _, err := decodeFrozenProjection(raw, digest, other); err == nil {
			t.Fatal("旧命名规则记录被接受")
		}
		// 即使重新计算摘要，也不能接受错版或不完整的结构。
		var w frozenProjectionWire
		check(t, json.Unmarshal(raw, &w))
		w.Format++
		bad, err := json.Marshal(w)
		check(t, err)
		if _, err := decodeFrozenProjection(bad, sha256.Sum256(bad), s.virtualConfig.Naming); err == nil {
			t.Fatal("错误格式版本被接受")
		}
		w.Format--
		w.File.Size = w.File.HeaderSize
		bad, err = json.Marshal(w)
		check(t, err)
		if _, err := decodeFrozenProjection(bad, sha256.Sum256(bad), s.virtualConfig.Naming); err == nil {
			t.Fatal("错误文件尺寸被接受")
		}
		got.file.CursorID = v.entries[p].file.CursorID
		entries[p] = got
	}
	check(t, rows.Err())
	check(t, rows.Close())
	if len(entries) != len(v.entries) || len(entries) == 0 {
		t.Fatal("持久记录数量错误")
	}
	restored := *v
	restored.entries = entries
	restored.store = reopened
	restored.resources = newVirtualResources(s.virtualConfig)
	for p := range entries {
		read := func(snap *VirtualSnapshot) []byte {
			f, err := snap.Open(ctx, p)
			check(t, err)
			raw, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
			check(t, f.Close())
			check(t, err)
			return raw
		}
		if !bytes.Equal(read(v), read(&restored)) {
			t.Fatal("持久计划虚拟输出变化", p)
		}
	}
	t.Logf("FROZEN_PROJECTION_WIRE_PASS entries=%d payload_bytes=%d identity_fields=true exact_bytes=true corrupt_rejected=true naming_rejected=true cursor_local=true", len(entries), total)
}
