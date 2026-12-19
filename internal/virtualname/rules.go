package virtualname

import (
	"fmt"
	"strings"
)

// Rules 为保存配置中的三个表达式与碟布局；不是音频输出规则。
type Rules struct {
	ReleaseTemplate string `json:"release_template"`
	DiscTemplate    string `json:"disc_template"`
	TrackTemplate   string `json:"track_template"`
	Layout          string `json:"layout"`
}

// RegistryOfManagedFields 仅登记已核实现有资料或可直接推导的字段。
// region 不等同 country；原始语言、发行组原始年份、音频规格均不在本版。
func RegistryOfManagedFields() Registry {
	return Registry{
		"album_artist.name":      {Release, Text},
		"album.title":            {Release, Text},
		"release.title":          {Release, Text},
		"release.edition":        {Release, Text},
		"release.date":           {Release, Text},
		"release.year":           {Release, Integer},
		"release.label":          {Release, Text},
		"release.catalog_number": {Release, Text},
		"release.disc_total":     {Release, Integer},
		"release.track_total":    {Release, Integer},
		"release.genre":          {Release, Text},
		"release.medium":         {Release, Text},
		"release.barcode":        {Release, Text},
		"disc.number":            {Disc, Integer},
		"disc.raw_number":        {Disc, Text},
		"disc.track_total":       {Disc, Integer},
		"disc.is_multi":          {Disc, Boolean},
		"track.number":           {Track, Integer},
		"track.raw_number":       {Track, Text},
		"track.title":            {Track, Text},
		"track.artist":           {Track, Text},
		"track.genre":            {Track, Text},
		"track.composer":         {Track, Text},
		"track.is_hidden":        {Track, Boolean},
	}
}

// Preset 与冻结原型的五类表达式完全一致。
func Preset(id string) (Rules, error) {
	r := Rules{
		ReleaseTemplate: `{album_artist.name|"未知艺术家"}/{release.title}`,
		DiscTemplate:    `Disc {disc.number:02}`,
		TrackTemplate:   `{track.number:02|"未知轨号"} - {track.title|"未知曲目"}`,
		Layout:          "multi",
	}
	switch id {
	case "simple":
	case "year":
		r.ReleaseTemplate = `{album_artist.name|"未知艺术家"}/{?release.year}{release.year} - {/}{release.title}{?release.edition} [{release.edition}]{/}`
	case "collector":
		r.ReleaseTemplate = `{album_artist.name|"未知艺术家"}/{album.title}/{release.title}{?release.edition} [{release.edition}]{/}{?release.catalog_number} [{release.catalog_number}]{/}`
	case "flat":
		r.Layout = "flat"
		r.TrackTemplate = `{?disc.is_multi}{disc.number:02}-{/}` + r.TrackTemplate
	case "artistflat":
		r.ReleaseTemplate = `{album_artist.name|"未知艺术家"} - {release.title}`
	default:
		return Rules{}, fmt.Errorf("未知命名预设")
	}
	return r, nil
}

type CompiledRules struct {
	release, disc, track *Template
	layout               string
}

// RuleError preserves the precise expression rejected by the authoritative compiler.
type RuleError struct {
	Field string
	Err   error
}

func (e *RuleError) Error() string { return e.Err.Error() }
func (e *RuleError) Unwrap() error { return e.Err }

func CompileRules(r Rules) (*CompiledRules, error) {
	if r.Layout != "multi" && r.Layout != "always" && r.Layout != "flat" {
		return nil, &RuleError{Field: "layout", Err: fmt.Errorf("未知碟片布局")}
	}
	reg := RegistryOfManagedFields()
	a, err := Compile(reg, Release, r.ReleaseTemplate)
	if err != nil {
		return nil, &RuleError{Field: "release_template", Err: fmt.Errorf("发行目录：%w", err)}
	}
	d, err := Compile(reg, Disc, r.DiscTemplate)
	if err != nil {
		return nil, &RuleError{Field: "disc_template", Err: fmt.Errorf("碟片目录：%w", err)}
	}
	t, err := Compile(reg, Track, r.TrackTemplate)
	if err != nil {
		return nil, &RuleError{Field: "track_template", Err: fmt.Errorf("文件名：%w", err)}
	}
	return &CompiledRules{release: a, disc: d, track: t, layout: r.Layout}, nil
}

// ReleasePath 仅生成安全基础路径，必须再由全局分配层确定实际占位。
func (r *CompiledRules) ReleasePath(v Values) (string, error) {
	parts, err := r.release.Render(v)
	if err != nil {
		return "", err
	}
	for i, p := range parts {
		parts[i], err = Component(p, "", false)
		if err != nil {
			return "", err
		}
	}
	out := strings.Join(parts, "/")
	if _, err := pathKey(out); err != nil {
		return "", err
	}
	return out, nil
}

// DiscComponent 空字符串表示明确平铺；未知结构不推定单碟。
func (r *CompiledRules) DiscComponent(v Values) (string, error) {
	if r.layout == "flat" {
		return "", nil
	}
	if multi, ok := v["disc.is_multi"].(bool); r.layout == "multi" && ok && !multi {
		return "", nil
	}
	parts, err := r.disc.Render(v)
	if err != nil {
		return "", err
	}
	return Component(parts[0], "", false)
}

// TrackComponent 保留既有 HTOA 的独立 00 命名合同；身份由调用者单独分配。
func (r *CompiledRules) TrackComponent(v Values) (string, error) {
	return r.TrackComponentForFormat(v, "")
}
func (r *CompiledRules) TrackComponentForFormat(v Values, format string) (string, error) {
	if format == "" {
		format = "flac"
	}
	if format != "flac" && format != "wav" && format != "ape" {
		return "", fmt.Errorf("音频扩展名无效")
	}
	if hidden, _ := v["track.is_hidden"].(bool); hidden {
		return Component("00 - HTOA", "", true)
	}
	parts, err := r.track.Render(v)
	if err != nil {
		return "", err
	}
	return componentWithExtension(parts[0], "", "."+format)
}
