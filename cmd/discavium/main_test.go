package main

import "testing"

func TestParseFileIDs(t *testing.T) {
	ids, err := parseFileIDs("12, 13,12")
	if err != nil || len(ids) != 3 || ids[0] != 12 || ids[1] != 13 || ids[2] != 12 {
		t.Fatal(ids, err)
	}
	for _, bad := range []string{"", "0", "-1", "1,", "1,unknown"} {
		if _, err := parseFileIDs(bad); err == nil {
			t.Fatal("接受无效 ID 清单", bad)
		}
	}
}
