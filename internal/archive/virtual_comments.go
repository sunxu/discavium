package archive

import (
	"encoding/json"
	"strconv"
	"strings"
)

// VirtualOutputVersion 纳入以后派生属性依赖；固定最小 FLAC 输出规则，不是可编辑映射语言。
const VirtualOutputVersion = 1

// 只使用 C02 已计算的生效值；不回退原 comments，不以原始编号代替规范编号。
// 原始未知字段、角色、内部身份仍保存在管理库，不进入首轮播放投影。
func virtualComments(m EffectiveMetadata) ([]string, error) {
	if m.Kind != "track" {
		return nil, ErrInvalidReleaseData
	}
	fields := map[string]EffectiveField{}
	for _, f := range m.Fields {
		if _, exists := fields[f.Field]; exists {
			return nil, ErrInvalidReleaseData
		}
		fields[f.Field] = f
	}
	out := make([]string, 0, 16)
	for _, rule := range []struct {
		field string
		key   string
		kind  string
	}{
		{"track_title", "TITLE", "text"},
		{"album_title", "ALBUM", "text"},
		{"album_credits", "ALBUMARTIST", "credit"},
		{"track_credits", "ARTIST", "credit"},
		{"track_number", "TRACKNUMBER", "number"},
		{"track_total", "TRACKTOTAL", "number"},
		{"disc_number", "DISCNUMBER", "number"},
		{"disc_total", "DISCTOTAL", "number"},
		{"release_date", "DATE", "text"},
		{"edition", "EDITION", "text"},
		{"label", "LABEL", "text"},
		{"catalog_number", "CATALOGNUMBER", "text"},
		{"genres", "GENRE", "list"},
		{"composers", "COMPOSER", "list"},
		{"comment", "COMMENT", "text"},
	} {
		f, ok := fields[rule.field]
		if !ok {
			return nil, ErrInvalidReleaseData
		}
		if f.State == "cleared" || string(f.Value) == "null" {
			continue
		}
		switch rule.kind {
		case "text":
			var v string
			if err := json.Unmarshal(f.Value, &v); err != nil {
				return nil, err
			}
			out = append(out, rule.key+"="+v)
		case "number":
			var v int64
			if err := json.Unmarshal(f.Value, &v); err != nil || v <= 0 {
				return nil, ErrInvalidReleaseData
			}
			out = append(out, rule.key+"="+strconv.FormatInt(v, 10))
		case "list":
			var list []string
			if err := json.Unmarshal(f.Value, &list); err != nil {
				return nil, err
			}
			for _, v := range list {
				out = append(out, rule.key+"="+v)
			}
		case "credit":
			var list []ArtistCredit
			if err := json.Unmarshal(f.Value, &list); err != nil {
				return nil, err
			}
			// 显式连接语按顺序原样输出；没有连接语则使用独立的同名标签，
			// 不凭空加逗号或把两个无连接语的姓名粘成一个。
			var group strings.Builder
			for i, v := range list {
				group.WriteString(v.CreditedName)
				group.WriteString(v.JoinPhrase)
				if v.JoinPhrase == "" || i == len(list)-1 {
					out = append(out, rule.key+"="+group.String())
					group.Reset()
				}
			}
		}
	}
	return out, nil
}
