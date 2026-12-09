package archive

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const recoveryScopeName = "recovery-scope"

// RecoveryScope 只在已打开的当前管理目录建立恢复域。标识属于本机管理实例，
// 不写原件、不进入 SQLite 备份；独立恢复目录获得不同恢复域。文件身份仅作为额外变化筛选。
func (s *Store) RecoveryScope() (string, error) {
	dbPath := filepath.Join(s.dataDir, "discavium.db")
	if err := checkManagementFile(dbPath); err != nil {
		return "", err
	}
	dbFile, err := os.Open(dbPath)
	if err != nil {
		return "", err
	}
	defer dbFile.Close()
	info, err := dbFile.Stat()
	if err != nil {
		return "", err
	}
	key, err := observedKey(dbFile, info)
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.dataDir, recoveryScopeName)
	if err = checkManagementFile(path); err != nil {
		return "", err
	}
	var raw [32]byte
	if _, err = rand.Read(raw[:]); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		// 中途失败不重建或覆盖已存在标识；下次启动拒绝损坏标识。
		_, writeErr := f.Write(raw[:])
		if err = errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
			return "", err
		}
	} else if !os.IsExist(err) {
		return "", err
	}
	if err = checkManagementFile(path); err != nil {
		return "", err
	}
	f, err = os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() != int64(len(raw)) || !singleLink(f, stat) {
		return "", errors.Join(errors.New("管理实例恢复标识无效；保留原件及管理目录，不自动覆盖"), err)
	}
	if _, err = io.ReadFull(f, raw[:]); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte("discavium-v070-recovery\x00" + s.dataDir + "\x00" + key + "\x00" + string(raw[:])))
	return hex.EncodeToString(sum[:]), nil
}
