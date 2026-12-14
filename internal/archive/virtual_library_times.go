package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"
)

type libraryStamp struct {
	digest string
	mtime  int64
}

func libraryTimestamp() int64 {
	// WinFsp 的时间表示精度为 100ns。只截断到已经发生的时刻，不制造未来时间。
	return time.Now().UnixNano() / 100 * 100
}

func nextLibraryStamp(old libraryStamp, digest string, now int64) (libraryStamp, error) {
	if len(digest) != 64 || now <= 0 || old.mtime < 0 {
		return libraryStamp{}, ErrReleaseConflict
	}
	if old.mtime > 0 && old.digest == digest {
		return old, nil
	}
	if old.mtime >= now {
		return libraryStamp{}, fmt.Errorf("%w: 系统时间未前进，无法安全记录新的虚拟文件时间", ErrReleaseConflict)
	}
	return libraryStamp{digest, now}, nil
}

// 只使用实际输出身份、直接成员名称及节点类型；内容改变不伪造目录成员改变。
func directoryMembership(files []VirtualFile) (map[string]string, error) {
	type member struct {
		Name    string
		Dir     bool
		TrackID int64
		Hidden  int64
	}
	dirs := map[string]map[string]member{"": {}}
	for _, file := range files {
		if !fs.ValidPath(file.Path) || file.Path == "." || strings.Contains(file.Path, "\\") {
			return nil, ErrReleaseConflict
		}
		parts := strings.Split(file.Path, "/")
		parent := ""
		for i, name := range parts {
			m := member{Name: name, Dir: i < len(parts)-1}
			if !m.Dir {
				id := outputIdentity(file)
				m.TrackID, m.Hidden = id[0], id[1]
			}
			if prior, ok := dirs[parent][name]; ok && (!m.Dir || prior != m) {
				return nil, ErrReleaseConflict
			}
			dirs[parent][name] = m
			if m.Dir {
				if parent == "" {
					parent = name
				} else {
					parent += "/" + name
				}
				if dirs[parent] == nil {
					dirs[parent] = map[string]member{}
				}
			}
		}
	}
	out := make(map[string]string, len(dirs))
	for path, children := range dirs {
		list := make([]member, 0, len(children))
		for _, m := range children {
			list = append(list, m)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		raw, err := json.Marshal(struct {
			Path     string
			Children []member
		}{path, list})
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		out[path] = hex.EncodeToString(sum[:])
	}
	return out, nil
}

func readLibraryFileStamps(ctx context.Context, tx *sql.Tx, files []VirtualFile) (map[[2]int64]libraryStamp, error) {
	// 使用真实 TrackID 范围和有限批次，不加载其他配置/筛选的整库时间。
	out := make(map[[2]int64]libraryStamp, len(files))
	const batch = 500
	for start := 0; start < len(files); start += batch {
		var ids []int64
		for _, f := range files[start:min(start+batch, len(files))] {
			ids = append(ids, f.TrackID)
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return nil, err
		}
		rows, err := tx.QueryContext(ctx, `SELECT track_id,hidden_id,dependency,mtime_ns FROM virtual_library_file_stamp
 WHERE track_id IN (SELECT value FROM json_each(?))`, string(raw))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var track, hidden int64
			var stamp libraryStamp
			if err = rows.Scan(&track, &hidden, &stamp.digest, &stamp.mtime); err != nil {
				rows.Close()
				return nil, err
			}
			out[[2]int64{track, hidden}] = stamp
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// 与成功准备的命名分配同事务提交；预览不调用。文件时间跨配置共享，
// 目录时间只保留配置当前成员树。不访问原音频、不读取帧、不重算 PCM。
func assignLibraryTimesTx(ctx context.Context, tx *sql.Tx, configID int64, v *VirtualSnapshot) error {
	now := libraryTimestamp()
	prior, err := readLibraryFileStamps(ctx, tx, v.files)
	if err != nil {
		return err
	}
	fileWrite, err := tx.PrepareContext(ctx, `INSERT INTO virtual_library_file_stamp(track_id,hidden_id,dependency,mtime_ns)
 VALUES(?,?,?,?) ON CONFLICT(track_id,hidden_id) DO UPDATE SET dependency=excluded.dependency,mtime_ns=excluded.mtime_ns`)
	if err != nil {
		return err
	}
	defer fileWrite.Close()
	for i, f := range v.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		id := [2]int64{f.TrackID, f.HTOAConfirmationID}
		stamp, err := nextLibraryStamp(prior[id], f.Dependency, now)
		if err != nil {
			return err
		}
		if stamp != prior[id] {
			if _, err = fileWrite.ExecContext(ctx, id[0], id[1], stamp.digest, stamp.mtime); err != nil {
				return err
			}
		}
		entry, ok := v.entries[f.Path]
		if !ok || entry.file != f {
			return ErrReleaseConflict
		}
		entry.file.MtimeNS = stamp.mtime
		v.entries[f.Path], v.files[i] = entry, entry.file
	}
	membership, err := directoryMembership(v.files)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT path,membership,mtime_ns FROM virtual_library_directory_stamp WHERE config_id=?", configID)
	if err != nil {
		return err
	}
	old := map[string]libraryStamp{}
	for rows.Next() {
		var p string
		var s libraryStamp
		if err = rows.Scan(&p, &s.digest, &s.mtime); err != nil {
			rows.Close()
			return err
		}
		old[p] = s
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	dirWrite, err := tx.PrepareContext(ctx, `INSERT INTO virtual_library_directory_stamp(config_id,path,membership,mtime_ns)
 VALUES(?,?,?,?) ON CONFLICT(config_id,path) DO UPDATE SET membership=excluded.membership,mtime_ns=excluded.mtime_ns`)
	if err != nil {
		return err
	}
	defer dirWrite.Close()
	v.directoryTimes = make(map[string]int64, len(membership))
	for p, digest := range membership {
		stamp, err := nextLibraryStamp(old[p], digest, now)
		if err != nil {
			return err
		}
		if stamp != old[p] {
			if _, err = dirWrite.ExecContext(ctx, configID, p, stamp.digest, stamp.mtime); err != nil {
				return err
			}
		}
		v.directoryTimes[p] = stamp.mtime
	}
	for p := range old {
		if _, ok := membership[p]; !ok {
			if _, err = tx.ExecContext(ctx, "DELETE FROM virtual_library_directory_stamp WHERE config_id=? AND path=?", configID, p); err != nil {
				return err
			}
		}
	}
	return nil
}
