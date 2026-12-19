package virtualname

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const MaxComponentBytes = 120
const MaxPathBytes = 512

func invalidComponentRune(r rune) bool {
	return unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r)
}
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if invalidComponentRune(r) {
			return '_'
		}
		return r
	}, norm.NFC.String(s))
}
func deviceName(s string) bool {
	base, _, _ := strings.Cut(s, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT") {
		switch base[3:] {
		case "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
			return true
		}
	}
	return false
}
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := 0
	for i < len(s) {
		_, size := utf8.DecodeRuneInString(s[i:])
		if i+size > n {
			break
		}
		i += size
	}
	return s[:i]
}

// Component 将单个渲染结果转换为跨平台保守组件。字段中的分隔符不会形成目录。
// 后缀用于显式消歧，必须保留；file 时由系统附加唯一 .flac 扩展名。
func Component(raw, suffix string, file bool) (string, error) {
	ext := ""
	if file {
		ext = ".flac"
	}
	return componentWithExtension(raw, suffix, ext)
}

// 输出扩展名只能来自确认计划，不允许用户模板提供。
func audioExtension(name string) string {
	for _, ext := range []string{".flac", ".wav", ".ape"} {
		if strings.HasSuffix(name, ext) {
			return ext
		}
	}
	return ""
}
func componentWithExtension(raw, suffix, ext string) (string, error) {
	file := ext != ""
	if !utf8.ValidString(raw) || !utf8.ValidString(suffix) {
		return "", fmt.Errorf("名称不是有效 UTF-8")
	}
	if file && HasAudioExtension(raw) {
		return "", fmt.Errorf("实际文件名已含音频扩展名")
	}
	base := strings.Trim(cleanText(raw), " .")
	suffix = strings.TrimRight(cleanText(suffix), " .")
	budget := MaxComponentBytes - len(suffix) - len(ext)
	if base == "" || budget <= 0 {
		return "", fmt.Errorf("组件为空或消歧后缀超长")
	}
	if deviceName(base) {
		base = "_" + base
	}
	stem := strings.TrimRight(cutBytes(base, budget), " .")
	if stem == "" {
		return "", fmt.Errorf("组件无法安全裁剪")
	}
	if file && HasAudioExtension(stem) {
		return "", fmt.Errorf("裁剪后的文件名已含音频扩展名")
	}
	if deviceName(stem + suffix + ext) {
		stem = strings.TrimRight(cutBytes("_"+stem, budget), " .")
	}
	if stem == "" || deviceName(stem+suffix+ext) || file && HasAudioExtension(stem+suffix) {
		return "", fmt.Errorf("组件无法安全表达")
	}
	result := stem + suffix + ext
	if !validComponent(result) {
		return "", fmt.Errorf("组件无法安全表达")
	}
	return result, nil
}

// CompareKey 使用规范化的完整 Unicode case folding；具体平台的别名仍需实挂验证。
func CompareKey(s string) string { return norm.NFC.String(cases.Fold().String(norm.NFC.String(s))) }
func validComponent(s string) bool {
	if s == "" || !utf8.ValidString(s) || len(s) > MaxComponentBytes || !norm.NFC.IsNormalString(s) || strings.Trim(s, " .") != s || deviceName(s) {
		return false
	}
	for _, r := range s {
		if invalidComponentRune(r) {
			return false
		}
	}
	return true
}
func pathKey(s string) (string, error) {
	if s == "" || len(s) > MaxPathBytes {
		return "", fmt.Errorf("路径为空或超过 %d 字节", MaxPathBytes)
	}
	parts := strings.Split(s, "/")
	if len(parts) > maxSegments+2 {
		return "", fmt.Errorf("完整路径层数超限")
	}
	for i, p := range parts {
		if !validComponent(p) {
			return "", fmt.Errorf("非法路径组件：%q", p)
		}
		parts[i] = CompareKey(p)
	}
	return strings.Join(parts, "/"), nil
}

type ClaimKind uint8

const (
	ReleaseDirectory ClaimKind = iota + 1
	DiscDirectory
	AudioFile
)

// Claim 以真实稳定业务身份声明末级发行、碟目录或音频文件；公共祖先不单独占有。
// HiddenID 只用于独立 HTOA 输出，与正式 TrackID 不混淆。
type Claim struct {
	Kind                                 ClaimKind
	ReleaseID, DiscID, TrackID, HiddenID int64
	Path                                 string
}
type claimIdentity struct {
	kind                         ClaimKind
	release, disc, track, hidden int64
}

func (c Claim) identity() (claimIdentity, error) {
	if c.ReleaseID <= 0 {
		return claimIdentity{}, fmt.Errorf("路径缺少发行身份")
	}
	switch c.Kind {
	case ReleaseDirectory:
		if c.DiscID != 0 || c.TrackID != 0 || c.HiddenID != 0 {
			return claimIdentity{}, fmt.Errorf("发行目录身份无效")
		}
	case DiscDirectory:
		if c.DiscID <= 0 || c.TrackID != 0 || c.HiddenID != 0 {
			return claimIdentity{}, fmt.Errorf("碟目录身份无效")
		}
	case AudioFile:
		if c.DiscID <= 0 || c.TrackID < 0 || c.HiddenID < 0 || (c.TrackID == 0) == (c.HiddenID == 0) {
			return claimIdentity{}, fmt.Errorf("音频文件身份无效")
		}
	default:
		return claimIdentity{}, fmt.Errorf("未知路径声明类型")
	}
	return claimIdentity{c.Kind, c.ReleaseID, c.DiscID, c.TrackID, c.HiddenID}, nil
}

// pathConflict exposes only the naming domain's relative output-path diagnostics.
func pathConflict(kind ClaimKind, format string, args ...any) error {
	field := "release_template"
	switch kind {
	case DiscDirectory:
		field = "disc_template"
	case AudioFile:
		field = "track_template"
	}
	return &RuleError{Field: field, Err: fmt.Errorf(format, args...)}
}

// ValidateClaims 检查全局路径（包括当前仍有效的稀疏占位），而非仅比较相邻排序行。
// 复杂度按总路径组件数；不读取文件、音频，也不写入分配记录。
func ValidateClaims(claims []Claim) error {
	paths := make(map[string]Claim, len(claims))
	owners := make(map[claimIdentity]string, len(claims))
	trackOwners := map[int64]claimIdentity{}
	hiddenOwners := map[int64]claimIdentity{}
	discOwners := map[int64]int64{}
	// 最终树的隐式公共目录也必须使用一致拼写；否则区分大小写平台与折叠平台会产生不同目录树。
	spellings := map[string]string{}
	for _, c := range claims {
		owner, err := c.identity()
		if err != nil {
			return err
		}
		key, err := pathKey(c.Path)
		if err != nil {
			return err
		}
		if c.DiscID > 0 {
			if old, ok := discOwners[c.DiscID]; ok && old != c.ReleaseID {
				return fmt.Errorf("同一碟属于多个发行")
			}
			discOwners[c.DiscID] = c.ReleaseID
		}
		if c.Kind == AudioFile {
			if c.TrackID > 0 {
				if old, ok := trackOwners[c.TrackID]; ok && old != owner {
					return fmt.Errorf("同一正式曲目存在多个归属")
				}
				trackOwners[c.TrackID] = owner
			} else {
				if old, ok := hiddenOwners[c.HiddenID]; ok && old != owner {
					return fmt.Errorf("同一隐藏音轨存在多个归属")
				}
				hiddenOwners[c.HiddenID] = owner
			}
			if ext := audioExtension(c.Path); ext == "" || HasAudioExtension(strings.TrimSuffix(c.Path, ext)) {
				return fmt.Errorf("音频文件扩展名无效：%s", c.Path)
			}
		}
		if old, ok := owners[owner]; ok && old != c.Path {
			return fmt.Errorf("同一对象声明多个路径：%s / %s", old, c.Path)
		}
		if old, ok := paths[key]; ok && old != c {
			return pathConflict(max(old.Kind, c.Kind), "全局路径冲突：%s / %s", old.Path, c.Path)
		}
		rawParts, keyParts := strings.Split(c.Path, "/"), strings.Split(key, "/")
		for i := 1; i < len(rawParts); i++ {
			prefix, raw := strings.Join(keyParts[:i], "/"), strings.Join(rawParts[:i], "/")
			if old, ok := spellings[prefix]; ok && old != raw {
				return pathConflict(ReleaseDirectory, "公共目录拼写冲突：%s / %s", old, raw)
			}
			spellings[prefix] = raw
		}
		owners[owner] = c.Path
		paths[key] = c
	}
	for key, c := range paths {
		if old, ok := spellings[key]; ok && old != c.Path {
			return pathConflict(c.Kind, "显式目录与隐式目录拼写冲突：%s / %s", c.Path, old)
		}
		parent := key
		for {
			pos := strings.LastIndexByte(parent, '/')
			if pos < 0 {
				break
			}
			parent = parent[:pos]
			a, ok := paths[parent]
			if !ok {
				continue
			}
			switch a.Kind {
			case AudioFile:
				return pathConflict(AudioFile, "文件成为其他路径祖先：%s / %s", a.Path, c.Path)
			case ReleaseDirectory:
				if c.Kind == ReleaseDirectory || a.ReleaseID != c.ReleaseID {
					return pathConflict(ReleaseDirectory, "独立发行目录相互嵌套或混合：%s / %s", a.Path, c.Path)
				}
			case DiscDirectory:
				if c.Kind != AudioFile || a.ReleaseID != c.ReleaseID || a.DiscID != c.DiscID {
					return pathConflict(DiscDirectory, "独立碟目录相互嵌套或混合：%s / %s", a.Path, c.Path)
				}
			}
		}
	}
	return nil
}
