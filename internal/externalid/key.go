// Package externalid 定义两个已批准来源的有限类型化身份，不提供插件运行时。
package externalid

import "strconv"

type Namespace string

const (
	MusicBrainz Namespace = "musicbrainz"
	Discogs     Namespace = "discogs"
)

type ObjectType string

const (
	Artist       ObjectType = "artist"
	ReleaseGroup ObjectType = "release_group"
	Release      ObjectType = "release"
	Track        ObjectType = "track"
	Recording    ObjectType = "recording"
	Master       ObjectType = "master"
)

// Key 是外部身份而非内部对象 ID；来源与对象类型均参与相等判断。
// Discogs 轨道位置不是全局身份，Master 不等同于 MusicBrainz ReleaseGroup。
type Key struct {
	Namespace  Namespace  `json:"namespace"`
	ObjectType ObjectType `json:"object_type"`
	ExternalID string     `json:"external_id"`
}

func (k Key) Valid() bool {
	switch k.Namespace {
	case MusicBrainz:
		switch k.ObjectType {
		case Artist, ReleaseGroup, Release, Track, Recording:
			return ValidMusicBrainzID(k.ExternalID)
		}
	case Discogs:
		switch k.ObjectType {
		case Artist, Master, Release:
			return validDiscogsID(k.ExternalID)
		}
	}
	return false
}

// ValidMusicBrainzID 保持现有 API 的规范小写 UUID 语法；不接受零值。
func ValidMusicBrainzID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, ch := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if ch != '-' {
				return false
			}
		} else if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return id != "00000000-0000-0000-0000-000000000000"
}

func validDiscogsID(id string) bool {
	// 单一规范十进制正整数表示，避免不同拼写产生两个身份。
	if len(id) == 0 || len(id) > 19 || id[0] == '0' {
		return false
	}
	for _, ch := range id {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0
}
