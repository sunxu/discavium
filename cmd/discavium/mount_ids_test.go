package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
)

func TestParseMountReleaseIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ids.json")
	write := func(body []byte) {
		t.Helper()
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ids := make([]int64, 100000)
	for i := range ids {
		ids[i] = 9000000000000000000 + int64(i)
	}
	body, err := json.Marshal(ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) <= 1<<20 || len(body) > maxMountSelectionBytes {
		t.Fatal("测试未覆盖大请求体", len(body))
	}
	write(body)
	got, err := parseMountReleaseIDs("", path, archive.MaxVirtualSnapshotReleases)
	if err != nil || !slices.Equal(got, ids) {
		t.Fatal("十万 ID 文件解析失败", len(got), err)
	}
	overflow, err := json.Marshal(append(ids, ids[len(ids)-1]+1))
	if err != nil {
		t.Fatal(err)
	}
	write(overflow)
	if _, err := parseMountReleaseIDs("", path, archive.MaxVirtualSnapshotReleases); err == nil {
		t.Fatal("接受超过十万发行版的文件")
	}
	for _, bad := range []string{"null", "[]", "[1,1]", "[0]", "[-1]", "[1.5]", "[1] trailing", "[9223372036854775808]"} {
		write([]byte(bad))
		if _, err := parseMountReleaseIDs("", path, 100000); err == nil {
			t.Fatal("接受无效清单", bad)
		}
	}
	write([]byte("[1]"))
	if _, err := parseMountReleaseIDs("1", path, 100000); err == nil {
		t.Fatal("接受两个选择来源")
	}
	if _, err := parseMountReleaseIDs("", "", 100000); err == nil {
		t.Fatal("接受空选择来源")
	}
	if got, err := parseMountReleaseIDs("2,1", "", 100000); err != nil || !slices.Equal(got, []int64{2, 1}) {
		t.Fatal(got, err)
	}
	if _, err := parseMountReleaseIDs("1,1", "", 100000); err == nil {
		t.Fatal("接受重复 ID")
	}
	write([]byte("[1]" + strings.Repeat(" ", maxMountSelectionBytes)))
	if _, err := parseMountReleaseIDs("", path, 100000); err == nil {
		t.Fatal("接受超限文件")
	}
}
