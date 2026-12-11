package archive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// 独立于 SQL 定义数量的 Schema 38 格式标识；旧库不通过此保护。
const currentDatabaseApplicationID = 0x44535638

var ErrLegacyDatabase = errors.New("不是当前 Discavium Schema 38 管理库；请使用独立空管理目录，保留原库及备份")

// 只读 SQLite 文件头，不启动 SQLite，也不创建 WAL/SHM 或尝试修复旧库。
func checkCurrentDatabaseHeader(path string) error {
	if err := checkManagementFile(path); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var header [100]byte
	if _, err = io.ReadFull(f, header[:]); err != nil {
		return errors.Join(ErrLegacyDatabase, err)
	}
	if !bytes.Equal(header[:16], []byte("SQLite format 3\x00")) || binary.BigEndian.Uint32(header[68:72]) != currentDatabaseApplicationID {
		return ErrLegacyDatabase
	}
	return nil
}

// 仅在确认独立管理目录为空时创建新库；失败不删除目录或现有文件。
func prepareDatabaseFile(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return false, checkCurrentDatabaseHeader(path)
	}
	if !os.IsNotExist(err) {
		return false, err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err = os.Lstat(path + suffix); !os.IsNotExist(err) {
			return false, errors.New("存在旧数据库附属文件或状态不明，拒绝初始化")
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return false, err
	}
	if len(entries) != 0 {
		return false, errors.New("管理目录非空且没有当前管理库；请使用独立空管理目录，保留原文件")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return false, err
	}
	return true, f.Close()
}
