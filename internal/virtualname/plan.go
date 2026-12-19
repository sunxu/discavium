package virtualname

import (
	"fmt"
	"path"
	"sort"
	"strings"
)

// Entry 仅描述实际拟输出的逻辑音频身份及已核实管理字段；不读取音频。
// HTOA 使用 HiddenID，TrackID 必须为 0。
type Entry struct {
	ReleaseID, DiscID, TrackID, HiddenID int64
	Values                               Values
	Format                               string
}

type PathPlan struct {
	Files        []Claim
	Reservations []Reservation
	// Assignments 仅为当前准备/发布的临时占位证据，不持久化普通对象。
	Assignments []Reservation
}

func namingSuffixes(v Values, names ...string) []string {
	var result []string
	for _, name := range names {
		var s string
		switch value := v[name].(type) {
		case string:
			s = strings.TrimSpace(value)
		case int64:
			if value > 0 {
				s = fmt.Sprint(value)
			}
		}
		if s != "" {
			result = append(result, " ["+s+"]")
		}
	}
	return result
}

func layerReservations(all []Reservation, kind ClaimKind) []Reservation {
	var out []Reservation
	for _, r := range all {
		if r.Base.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

// PlanPaths 统一发行→碟→文件三层分配，并最后合并全局路径校验。
// retained 只能包含调用方重验的当前命名空间稀疏记录；published 是同配置/模板临时占位。
func PlanPaths(r Rules, entries []Entry, retained, published []Reservation) (PathPlan, error) {
	var out PathPlan
	compiled, err := CompileRules(r)
	if err != nil {
		return out, err
	}
	for _, list := range [][]Reservation{retained, published} {
		for _, reservation := range list {
			if _, err := validateReservation(reservation); err != nil {
				return out, err
			}
		}
	}
	type prepared struct {
		entry      Entry
		disc, file string
	}
	ready := make([]prepared, 0, len(entries))
	releases := map[int64]Candidate{}
	discOwners := map[int64]int64{}
	discComponents := map[int64]string{}
	for _, e := range entries {
		id := Claim{Kind: AudioFile, ReleaseID: e.ReleaseID, DiscID: e.DiscID, TrackID: e.TrackID, HiddenID: e.HiddenID}
		if _, err := id.identity(); err != nil {
			return out, err
		}
		if hidden, _ := e.Values["track.is_hidden"].(bool); hidden != (e.HiddenID > 0) {
			return out, fmt.Errorf("隐藏音轨字段与独立身份不符")
		}
		rp, err := compiled.ReleasePath(e.Values)
		if err != nil {
			return out, &RuleError{Field: "release_template", Err: fmt.Errorf("发行 %d：%w", e.ReleaseID, err)}
		}
		base := Claim{Kind: ReleaseDirectory, ReleaseID: e.ReleaseID, Path: rp}
		if existing, ok := releases[e.ReleaseID]; ok && existing.Base != base {
			return out, fmt.Errorf("同一发行展开为多个目录")
		}
		releases[e.ReleaseID] = Candidate{Base: base, Suffixes: namingSuffixes(e.Values, "release.edition", "release.year", "release.catalog_number")}
		d, err := compiled.DiscComponent(e.Values)
		if err != nil {
			return out, &RuleError{Field: "disc_template", Err: fmt.Errorf("碟片 %d：%w", e.DiscID, err)}
		}
		if owner, ok := discOwners[e.DiscID]; ok && (owner != e.ReleaseID || discComponents[e.DiscID] != d) {
			return out, fmt.Errorf("同一碟片展开为多个目录或发行")
		}
		discOwners[e.DiscID], discComponents[e.DiscID] = e.ReleaseID, d
		f, err := compiled.TrackComponentForFormat(e.Values, e.Format)
		if err != nil {
			return out, &RuleError{Field: "track_template", Err: fmt.Errorf("曲目 %d/%d：%w", e.TrackID, e.HiddenID, err)}
		}
		ready = append(ready, prepared{e, d, f})
	}

	var candidates []Candidate
	for _, c := range releases {
		candidates = append(candidates, c)
	}
	releaseAlloc, err := AllocateLayer(ReleaseDirectory, candidates, layerReservations(retained, ReleaseDirectory), layerReservations(published, ReleaseDirectory), nil)
	if err != nil {
		return out, err
	}
	releasePaths := map[int64]string{}
	for _, c := range releaseAlloc.Claims {
		releasePaths[c.ReleaseID] = c.Path
	}
	parentClaims := append([]Claim(nil), releaseAlloc.Claims...)
	for _, p := range releaseAlloc.Reservations {
		parentClaims = append(parentClaims, p.Assigned)
	}
	out.Reservations = append(out.Reservations, releaseAlloc.Reservations...)
	for _, c := range releaseAlloc.Claims {
		out.Assignments = append(out.Assignments, Reservation{releases[c.ReleaseID].Base, c})
	}

	discs := map[int64]Candidate{}
	for _, p := range ready {
		e := p.entry
		if p.disc == "" {
			continue
		}
		discs[e.DiscID] = Candidate{Base: Claim{Kind: DiscDirectory, ReleaseID: e.ReleaseID, DiscID: e.DiscID,
			Path: releasePaths[e.ReleaseID] + "/" + p.disc}, Suffixes: namingSuffixes(e.Values, "disc.number", "disc.raw_number")}
	}
	// 已选父目录变化时，子记录必须重验或移除；范围外仍有效父目录占位保持。
	discRetained := []Reservation{}
	for _, v := range layerReservations(retained, DiscDirectory) {
		if component, known := discComponents[v.Base.DiscID]; known && component == "" {
			continue
		}
		if p, ok := releasePaths[v.Base.ReleaseID]; ok && path.Dir(v.Base.Path) != p {
			continue
		}
		discRetained = append(discRetained, v)
	}
	candidates = candidates[:0]
	for _, c := range discs {
		candidates = append(candidates, c)
	}
	discAlloc, err := AllocateLayer(DiscDirectory, candidates, discRetained, layerReservations(published, DiscDirectory), parentClaims)
	if err != nil {
		return PathPlan{}, err
	}
	discPaths := map[int64]string{}
	for _, c := range discAlloc.Claims {
		discPaths[c.DiscID] = c.Path
		out.Assignments = append(out.Assignments, Reservation{discs[c.DiscID].Base, c})
	}
	for discID, releaseID := range discOwners {
		if discComponents[discID] == "" {
			discPaths[discID] = releasePaths[releaseID]
		}
	}
	parentClaims = append(parentClaims, discAlloc.Claims...)
	for _, p := range discAlloc.Reservations {
		parentClaims = append(parentClaims, p.Assigned)
	}
	out.Reservations = append(out.Reservations, discAlloc.Reservations...)

	files := map[claimIdentity]Candidate{}
	candidates = candidates[:0]
	for _, p := range ready {
		e := p.entry
		c := Claim{Kind: AudioFile, ReleaseID: e.ReleaseID, DiscID: e.DiscID, TrackID: e.TrackID, HiddenID: e.HiddenID,
			Path: discPaths[e.DiscID] + "/" + p.file}
		id, _ := c.identity()
		if _, ok := files[id]; ok {
			return PathPlan{}, fmt.Errorf("重复输出逻辑身份")
		}
		v := Candidate{Base: c, Suffixes: namingSuffixes(e.Values, "disc.number", "track.number", "track.raw_number")}
		files[id] = v
		candidates = append(candidates, v)
	}
	fileRetained := []Reservation{}
	for _, v := range layerReservations(retained, AudioFile) {
		if p, ok := discPaths[v.Base.DiscID]; ok && path.Dir(v.Base.Path) != p {
			continue
		}
		if p, ok := releasePaths[v.Base.ReleaseID]; ok && !strings.HasPrefix(v.Base.Path, p+"/") {
			continue
		}
		fileRetained = append(fileRetained, v)
	}
	fileAlloc, err := AllocateLayer(AudioFile, candidates, fileRetained, layerReservations(published, AudioFile), parentClaims)
	if err != nil {
		return PathPlan{}, err
	}
	out.Files = fileAlloc.Claims
	out.Reservations = append(out.Reservations, fileAlloc.Reservations...)
	for _, c := range out.Files {
		id, _ := c.identity()
		out.Assignments = append(out.Assignments, Reservation{files[id].Base, c})
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Path < out.Files[j].Path })
	return out, nil
}
