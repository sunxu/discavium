package virtualname

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
)

// Candidate 的 Base 是已安全清理的当前基础路径；Suffixes 仅由调用者提供可靠业务消歧资料。
// 发行、碟、曲目依次分配，后级基础路径必须使用前级已分配目录。
type Candidate struct {
	Base     Claim
	Suffixes []string
}

// Reservation 仅保存实际冲突参与者的当前基础路径和分配结果，不保存历史树。
type Reservation struct {
	Base     Claim
	Assigned Claim
}

type Allocation struct {
	Claims       []Claim
	Reservations []Reservation
}

func identityLess(a, b claimIdentity) bool {
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	if a.release != b.release {
		return a.release < b.release
	}
	if a.disc != b.disc {
		return a.disc < b.disc
	}
	if a.track != b.track {
		return a.track < b.track
	}
	return a.hidden < b.hidden
}
func validateReservation(r Reservation) (claimIdentity, error) {
	a, e := r.Base.identity()
	if e != nil {
		return a, e
	}
	b, e := r.Assigned.identity()
	if e != nil || a != b {
		return a, fmt.Errorf("分配身份不一致")
	}
	if _, e = pathKey(r.Base.Path); e != nil {
		return a, e
	}
	if _, e = pathKey(r.Assigned.Path); e != nil {
		return a, e
	}
	p, _ := splitPath(r.Base.Path)
	q, _ := splitPath(r.Assigned.Path)
	if p != q {
		return a, fmt.Errorf("消歧不得改变父目录")
	}
	if ext := audioExtension(r.Base.Path); r.Base.Kind == AudioFile && (ext == "" || audioExtension(r.Assigned.Path) != ext || HasAudioExtension(strings.TrimSuffix(r.Base.Path, ext)) || HasAudioExtension(strings.TrimSuffix(r.Assigned.Path, ext))) {
		return a, fmt.Errorf("音频分配扩展名无效")
	}
	return a, nil
}
func splitPath(s string) (string, string) {
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		return s[:i+1], s[i+1:]
	}
	return "", s
}
func suffixed(c Claim, suffix string) (Claim, error) {
	parent, name := splitPath(c.Path)
	ext := ""
	if c.Kind == AudioFile {
		ext = audioExtension(name)
		if ext == "" {
			return Claim{}, fmt.Errorf("音频扩展名无效")
		}
		name = strings.TrimSuffix(name, ext)
	}
	name, e := componentWithExtension(name, suffix, ext)
	if e != nil {
		return Claim{}, e
	}
	c.Path = parent + name
	return c, nil
}
func stableSuffix(id claimIdentity, n int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d/%d/%d/%d/%d", id.kind, id.release, id.disc, id.track, id.hidden)))
	return " [" + fmt.Sprintf("%x", sum)[:n] + "]"
}

// AllocateLayer 分配同一类型的完整当前范围，并保留仍有效的范围外稀疏占位。
// 调用方只传入当前配置/模板命名空间且已核对基础依赖的 reservations；删除对象及父目录变化时先剔除受影响的记录。
// published 是同配置同模板的当前可识别占位，仅用于新冲突保持原拥有者，不自动持久化普通对象。
// parents 是前级实际路径声明，用于阻止全局祖先及跨所有权冲突。成功返回仍只是计划，由准备事务决定是否写入。
func AllocateLayer(kind ClaimKind, candidates []Candidate, reservations, published []Reservation, parents []Claim) (Allocation, error) {
	var result Allocation
	current := make(map[claimIdentity]Candidate, len(candidates))
	order := make([]claimIdentity, 0, len(candidates))
	for _, c := range candidates {
		id, e := c.Base.identity()
		if e != nil || id.kind != kind {
			return result, fmt.Errorf("候选分配身份无效")
		}
		if _, e = validateReservation(Reservation{c.Base, c.Base}); e != nil {
			return result, e
		}
		if _, ok := current[id]; ok {
			return result, fmt.Errorf("重复候选身份")
		}
		current[id] = c
		order = append(order, id)
	}
	sort.Slice(order, func(i, j int) bool { return identityLess(order[i], order[j]) })
	assignments := map[claimIdentity]Reservation{}
	occupied := map[string]claimIdentity{}
	sparse := map[claimIdentity]bool{}
	claim := func(id claimIdentity, r Reservation) error {
		key, e := pathKey(r.Assigned.Path)
		if e != nil {
			return e
		}
		if old, ok := occupied[key]; ok && old != id {
			return fmt.Errorf("已有分配冲突：%s", r.Assigned.Path)
		}
		if old, ok := assignments[id]; ok && old != r {
			return fmt.Errorf("已有身份多重分配")
		}
		assignments[id] = r
		occupied[key] = id
		return nil
	}
	for _, r := range reservations {
		id, e := validateReservation(r)
		if e != nil || id.kind != kind {
			return result, fmt.Errorf("稀疏分配记录无效")
		}
		if c, ok := current[id]; ok && c.Base != r.Base {
			continue
		}
		if e = claim(id, r); e != nil {
			return result, e
		}
		sparse[id] = true
	}
	// 已发布普通拥有者仅在仍适用且未被稀疏记录占用时优先；不将发布树整体保存。
	for _, r := range published {
		id, e := validateReservation(r)
		if e != nil || id.kind != kind {
			return result, fmt.Errorf("已发布占位无效")
		}
		c, ok := current[id]
		if !ok || c.Base != r.Base {
			continue
		}
		if _, ok = assignments[id]; ok {
			continue
		}
		key, _ := pathKey(r.Assigned.Path)
		if _, ok = occupied[key]; ok {
			continue
		}
		if e = claim(id, r); e != nil {
			return result, e
		}
		if r.Base.Path != r.Assigned.Path {
			sparse[id] = true
		}
	}
	for _, id := range order {
		if _, ok := assignments[id]; ok {
			continue
		}
		c := current[id]
		assigned := c.Base
		key, _ := pathKey(assigned.Path)
		if old, ok := occupied[key]; ok && old != id {
			sparse[id] = true
			sparse[old] = true
			alternatives := append([]string(nil), c.Suffixes...)
			for n := 8; n <= 64; n += 8 {
				alternatives = append(alternatives, stableSuffix(id, n))
			}
			found := false
			for _, suffix := range alternatives {
				if strings.TrimSpace(suffix) == "" {
					continue
				}
				a, e := suffixed(c.Base, suffix)
				if e != nil {
					continue
				}
				key, e = pathKey(a.Path)
				if e != nil {
					continue
				}
				if old, ok := occupied[key]; ok && old != id {
					sparse[old] = true
					continue
				}
				assigned = a
				found = true
				break
			}
			if !found {
				return Allocation{}, fmt.Errorf("无法安全消歧：%s", c.Base.Path)
			}
		}
		if e := claim(id, Reservation{c.Base, assigned}); e != nil {
			return Allocation{}, e
		}
	}
	all := append([]Claim(nil), parents...)
	for _, r := range assignments {
		all = append(all, r.Assigned)
	}
	if e := ValidateClaims(all); e != nil {
		return Allocation{}, e
	}
	for _, id := range order {
		result.Claims = append(result.Claims, assignments[id].Assigned)
	}
	ids := make([]claimIdentity, 0, len(sparse))
	for id := range sparse {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return identityLess(ids[i], ids[j]) })
	for _, id := range ids {
		result.Reservations = append(result.Reservations, assignments[id])
	}
	return result, nil
}
