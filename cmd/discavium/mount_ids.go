package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/sunxu/discavium/internal/archive"
)

// 文件输入避免系统命令行长度限制；公开调用仍使用正式 Store 容量上限。
func parseMountReleaseIDs(inline, filePath string, limit int) ([]int64, error) {
	if (inline == "") == (filePath == "") {
		return nil, errors.New("必须且只能指定一种发行版 ID 来源")
	}
	var ids []int64
	if filePath == "" {
		var err error
		ids, err = parseFileIDs(inline)
		if err != nil {
			return nil, err
		}
	} else {
		info, err := os.Stat(filePath)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxMountSelectionBytes {
			return nil, archive.ErrInvalidReleaseData
		}
		f, err := os.Open(filePath)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, maxMountSelectionBytes+1))
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if len(data) > maxMountSelectionBytes {
			return nil, archive.ErrInvalidReleaseData
		}
		if err := json.Unmarshal(data, &ids); err != nil {
			return nil, err
		}
	}
	if len(ids) == 0 || len(ids) > limit {
		return nil, archive.ErrInvalidReleaseData
	}
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, archive.ErrInvalidReleaseData
		}
		if _, ok := seen[id]; ok {
			return nil, archive.ErrInvalidReleaseData
		}
		seen[id] = struct{}{}
	}
	return ids, nil
}
