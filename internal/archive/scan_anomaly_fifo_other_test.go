//go:build !unix

package archive

import "errors"

// 非 unix 平台（Windows）不提供命名管道夹具，测试按环境不支持相应跳过。
func mkfifoFixture(path string) error {
	return errors.New("此平台不支持命名管道夹具")
}
