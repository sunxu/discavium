package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"reflect"
	"testing"
)

// 仅验证冻结输出计划的持久化往返，不接入挂载快路径。
// 明确保存未导出的固定观察字段，不能只序列化可见的文件信息。
type experimentProjectionObservation struct {
	Identity [6]int64
	Paths    [4]string
}

func experimentEncodeObservation(v verifySource) experimentProjectionObservation {
	return experimentProjectionObservation{[6]int64{v.storage, v.binding, v.version, v.scan, v.size, v.mtime}, [4]string{v.path, v.key, v.root, v.rootKey}}
}

func (v experimentProjectionObservation) source() verifySource {
	return verifySource{storage: v.Identity[0], binding: v.Identity[1], version: v.Identity[2], scan: v.Identity[3], size: v.Identity[4], mtime: v.Identity[5], path: v.Paths[0], key: v.Paths[1], root: v.Paths[2], rootKey: v.Paths[3]}
}

type experimentProjectionRecord struct {
	Format              int
	File                VirtualFile
	Observation         experimentProjectionObservation
	MetadataHash        [32]byte
	Comments            []string
	Cover               *CoverImage
	CUE                 *virtualCUEEvidence
	CUEObservation      *experimentProjectionObservation
	Composite           *frozenCompositeEvidence
	CompositeObservation *experimentProjectionObservation
	PartObservations    []experimentProjectionObservation
}

func experimentEncodeProjection(entry frozenVirtualTrack) ([]byte, error) {
	f := entry.file
	// 快照级额外分页游标由最终集合分配，不属于单条派生事实。
	f.CursorID = 0
	v := experimentProjectionRecord{Format: 1, File: f, Observation: experimentEncodeObservation(entry.observation), MetadataHash: entry.metadataHash, Comments: entry.comments, Cover: entry.cover, CUE: entry.cue, Composite: entry.composite}
	if entry.cue != nil {
		o := experimentEncodeObservation(entry.cue.observed)
		v.CUEObservation = &o
	}
	if entry.composite != nil {
		o := experimentEncodeObservation(entry.composite.observed)
		v.CompositeObservation = &o
		for _, p := range entry.composite.Parts {
			v.PartObservations = append(v.PartObservations, experimentEncodeObservation(p.observed))
		}
	}
	return json.Marshal(v)
}

func experimentDecodeProjection(body []byte, digest string) (frozenVirtualTrack, error) {
	var out frozenVirtualTrack
	sum := sha256.Sum256(body)
	if len(body) > 1<<20 || hex.EncodeToString(sum[:]) != digest {
		return out, ErrReleaseConflict
	}
	var v experimentProjectionRecord
	if err := json.Unmarshal(body, &v); err != nil {
		return out, err
	}
	if v.Format != 1 || v.File.Path == "" || v.File.CursorID != 0 || v.File.Size <= v.File.HeaderSize || v.File.HeaderSize < 42 ||
		(v.CUE == nil) != (v.CUEObservation == nil) || (v.Composite == nil) != (v.CompositeObservation == nil) ||
		(v.CUE != nil && v.Composite != nil) || (v.Composite == nil && len(v.PartObservations) != 0) {
		return out, ErrReleaseConflict
	}
	if v.CUE != nil {
		v.CUE.observed = v.CUEObservation.source()
	}
	if v.Composite != nil {
		if len(v.Composite.Parts) != len(v.PartObservations) {
			return out, ErrReleaseConflict
		}
		v.Composite.observed = v.CompositeObservation.source()
		for i := range v.Composite.Parts {
			v.Composite.Parts[i].observed = v.PartObservations[i].source()
		}
	}
	return frozenVirtualTrack{file: v.File, observation: v.Observation.source(), metadataHash: v.MetadataHash, comments: v.Comments, cover: v.Cover, cue: v.CUE, composite: v.Composite}, nil
}

func experimentProjectionRoundTrip(t *testing.T, s *Store, snapshot *VirtualSnapshot) {
	t.Helper()
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS experiment_projection_record (
 path TEXT PRIMARY KEY, digest TEXT NOT NULL, body BLOB NOT NULL)`)
	check(t, err)
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "DELETE FROM experiment_projection_record")
	check(t, err)
	var size int
	for _, entry := range snapshot.entries {
		body, err := experimentEncodeProjection(entry)
		check(t, err)
		sum := sha256.Sum256(body)
		digest := hex.EncodeToString(sum[:])
		_, err = tx.ExecContext(ctx, "INSERT INTO experiment_projection_record VALUES(?,?,?)", entry.file.Path, digest, body)
		check(t, err)
		size += len(body)
		bad := bytes.Clone(body)
		bad[len(bad)-1] ^= 1
		if _, err := experimentDecodeProjection(bad, digest); err == nil {
			t.Fatal("损坏投影未拒绝")
		}
	}
	check(t, tx.Commit())

	// 新 Store 连接，独立资源缓存；不调用 PrepareVirtualSnapshot 或读取逐轨计划。
	reader, err := OpenConfigured(ctx, s.dataDir, s.virtualConfig)
	check(t, err)
	defer reader.Close()
	loaded := &VirtualSnapshot{store: reader, resources: newVirtualResources(reader.virtualConfig), entries: make(map[string]frozenVirtualTrack)}
	rows, err := reader.db.QueryContext(ctx, "SELECT path,digest,body FROM experiment_projection_record ORDER BY path")
	check(t, err)
	for rows.Next() {
		var path, digest string
		var body []byte
		check(t, rows.Scan(&path, &digest, &body))
		entry, err := experimentDecodeProjection(body, digest)
		check(t, err)
		expected, ok := snapshot.entries[path]
		expected.file.CursorID = 0
		if !ok || !reflect.DeepEqual(expected, entry) {
			t.Fatal("冻结计划往返不等价", path)
		}
		loaded.entries[path] = entry
	}
	check(t, rows.Err())
	check(t, rows.Close())
	if len(loaded.entries) != len(snapshot.entries) {
		t.Fatal("投影集合不完整")
	}
	ordinary, cueFiles, composite, htoa := 0, 0, 0, 0
	for path, entry := range loaded.entries {
		read := func(v *VirtualSnapshot) []byte {
			f, err := v.Open(ctx, path)
			check(t, err)
			body, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
			check(t, f.Close())
			check(t, err)
			return body
		}
		actual, expected := read(loaded), read(snapshot)
		if int64(len(actual)) != entry.file.Size || !bytes.Equal(actual, expected) {
			t.Fatal("持久计划生成字节变化", path)
		}
		switch {
		case entry.file.HTOAConfirmationID != 0:
			htoa++
		case entry.composite != nil:
			composite++
		case entry.cue != nil:
			cueFiles++
		default:
			ordinary++
		}
	}
	if loaded.ResourceStats().ActiveHandles != 0 || loaded.ResourceStats().HeaderBytes != 0 {
		t.Fatal("资源未释放")
	}
	t.Logf("PROJECTION_ROUNDTRIP_EXPERIMENT_PASS files=%d ordinary=%d cue=%d composite=%d htoa=%d payload_bytes=%d exact_plan=true byte_equal=true new_store=true no_replan=true corrupt_rejected=true released=true", len(loaded.entries), ordinary, cueFiles, composite, htoa, size)
}
