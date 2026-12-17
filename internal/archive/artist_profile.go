package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

var artistProfileFields = []string{"name", "sort_name", "aliases", "country", "type", "begin", "end", "disambiguation"}

type ArtistProfileField struct {
	Value     string `json:"value"`
	Origin    string `json:"origin"` // local, initial, manual, musicbrainz, unknown
	AdoptedAt string `json:"adopted_at,omitempty"`
}
type ArtistProfile struct {
	ArtistID         int64                         `json:"artist_id"`
	Revision         int64                         `json:"revision"`
	MBID             string                        `json:"mbid,omitempty"`
	Fields           map[string]ArtistProfileField `json:"fields"`
	InitialSource    map[string]string             `json:"initial_source"`
	InitialFetchedAt string                        `json:"initial_fetched_at,omitempty"`
}
type ArtistProfileSource struct {
	ArtistID    int64             `json:"artist_id"`
	MBID        string            `json:"mbid"`
	EvidenceKey string            `json:"evidence_key"`
	FetchedAt   string            `json:"fetched_at"`
	Cached      bool              `json:"cached"`
	Values      map[string]string `json:"values"`
}
type ArtistProfileChange struct {
	ArtistID   int64             `json:"artist_id"`
	Manual     map[string]string `json:"manual,omitempty"`
	Adopt      []string          `json:"adopt,omitempty"`
	SourceKey  string            `json:"source_key,omitempty"`
	SourceMBID string            `json:"source_mbid,omitempty"`
}
type ArtistProfilePreview struct {
	Change      ArtistProfileChange           `json:"change"`
	Before      ArtistProfile                 `json:"before"`
	After       map[string]ArtistProfileField `json:"after"`
	Source      *ArtistProfileSource          `json:"source,omitempty"`
	EvidenceKey string                        `json:"evidence_key"`
}

func profileValues(a musicbrainz.CatalogArtist) map[string]string {
	v := map[string]string{"name": a.Name, "sort_name": a.SortName, "country": a.Country, "type": a.Type, "disambiguation": a.Disambiguation, "begin": "", "end": "", "aliases": ""}
	if a.LifeSpan != nil {
		if a.LifeSpan.Begin != nil {
			v["begin"] = *a.LifeSpan.Begin
		}
		if a.LifeSpan.End != nil {
			v["end"] = *a.LifeSpan.End
		}
	}
	aliases := []string{}
	for _, a := range a.Aliases {
		if !slices.Contains(aliases, a.Name) {
			aliases = append(aliases, a.Name)
		}
	}
	v["aliases"] = strings.Join(aliases, "\n")
	return v
}
func readArtistProfile(ctx context.Context, tx *sql.Tx, id int64) (ArtistProfile, error) {
	out := ArtistProfile{ArtistID: id, Fields: map[string]ArtistProfileField{}, InitialSource: map[string]string{}}
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	var name string
	if err := tx.QueryRowContext(ctx, "SELECT name FROM artist WHERE id=?", id).Scan(&name); err != nil {
		return out, err
	}
	for _, f := range artistProfileFields {
		out.Fields[f] = ArtistProfileField{Origin: "unknown"}
	}
	out.Fields["name"] = ArtistProfileField{Value: name, Origin: "local"}
	if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN count(*)=1 THEN min(external_id) ELSE '' END FROM external_identity WHERE namespace='musicbrainz' AND object_type='artist' AND artist_id=? AND ended_at IS NULL`, id).Scan(&out.MBID); err != nil {
		return out, err
	}
	var raw string
	var confirmed string
	err := tx.QueryRowContext(ctx, `SELECT r.source_json,r.fetched_at,r.confirmed_at FROM catalog_identity_receipt r JOIN external_identity i ON i.catalog_receipt_id=r.id AND i.ended_at IS NULL WHERE r.artist_id=? AND r.external_id=? AND r.object_type='artist' ORDER BY r.id LIMIT 1`, id, out.MBID).Scan(&raw, &out.InitialFetchedAt, &confirmed)
	if err == nil {
		var a musicbrainz.CatalogArtist
		if err = json.Unmarshal([]byte(raw), &a); err != nil {
			return out, err
		}
		out.InitialSource = profileValues(a)
		if a.Name == name {
			out.Fields["name"] = ArtistProfileField{Value: name, Origin: "initial", AdoptedAt: confirmed}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	var result string
	err = tx.QueryRowContext(ctx, "SELECT id,result_json FROM artist_profile_receipt WHERE artist_id=? ORDER BY id DESC LIMIT 1", id).Scan(&out.Revision, &result)
	if err == nil {
		var p ArtistProfilePreview
		if err = json.Unmarshal([]byte(result), &p); err != nil {
			return out, err
		}
		for k, f := range p.After {
			if k != "name" || f.Value == name {
				out.Fields[k] = f
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	return out, nil
}
func (s *Store) ArtistProfile(ctx context.Context, id int64) (ArtistProfile, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ArtistProfile{}, err
	}
	defer tx.Rollback()
	out, err := readArtistProfile(ctx, tx, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func artistProfileSource(ctx context.Context, p ArtistProfile, snapshot musicbrainz.SourceResult[musicbrainz.CatalogArtist]) (ArtistProfileSource, error) {
	if p.MBID == "" || p.MBID != snapshot.Value.ID {
		return ArtistProfileSource{}, ErrReleaseConflict
	}
	v, err := catalogArtistEvidence(snapshot)
	if err != nil {
		return ArtistProfileSource{}, err
	}
	return ArtistProfileSource{ArtistID: p.ArtistID, MBID: p.MBID, EvidenceKey: v.EvidenceKey, FetchedAt: v.FetchedAt, Cached: snapshot.Cached, Values: profileValues(v.Source)}, nil
}
func (s *Store) ArtistProfileSource(ctx context.Context, id int64, snapshot musicbrainz.SourceResult[musicbrainz.CatalogArtist]) (ArtistProfileSource, error) {
	p, err := s.ArtistProfile(ctx, id)
	if err != nil {
		return ArtistProfileSource{}, err
	}
	return artistProfileSource(ctx, p, snapshot)
}
func validProfileValue(k, v string) bool {
	if !utf8.ValidString(v) || len(v) > 4096 || strings.ContainsRune(v, 0) {
		return false
	}
	if k == "name" {
		return validReleaseText(v)
	}
	if v == "" {
		return true
	}
	if k == "aliases" {
		for _, a := range strings.Split(v, "\n") {
			if !validReleaseText(a) {
				return false
			}
		}
		return true
	}
	if k == "begin" || k == "end" {
		return validReleaseDate(&v)
	}
	return validReleaseText(v)
}
func normalizeArtistProfileChange(in ArtistProfileChange) (ArtistProfileChange, error) {
	if in.ArtistID <= 0 || len(in.Manual)+len(in.Adopt) == 0 || len(in.Manual)+len(in.Adopt) > len(artistProfileFields) {
		return in, ErrInvalidReleaseData
	}
	if len(in.Adopt) == 0 {
		if in.SourceKey != "" || in.SourceMBID != "" {
			return in, ErrInvalidReleaseData
		}
	} else if len(in.SourceKey) != 64 || len(in.SourceMBID) != 36 {
		return in, ErrInvalidReleaseData
	}
	manual := map[string]string{}
	for k, v := range in.Manual {
		v = strings.TrimSpace(v)
		if !slices.Contains(artistProfileFields, k) || !validProfileValue(k, v) {
			return in, ErrInvalidReleaseData
		}
		manual[k] = v
	}
	in.Manual = manual
	in.Adopt = slices.Clone(in.Adopt)
	slices.Sort(in.Adopt)
	for i, k := range in.Adopt {
		if !slices.Contains(artistProfileFields, k) || i > 0 && k == in.Adopt[i-1] {
			return in, ErrInvalidReleaseData
		}
		if _, ok := manual[k]; ok {
			return in, ErrInvalidReleaseData
		}
	}
	return in, nil
}
func profilePreviewTx(ctx context.Context, tx *sql.Tx, in ArtistProfileChange, snapshot *musicbrainz.SourceResult[musicbrainz.CatalogArtist]) (ArtistProfilePreview, error) {
	in, err := normalizeArtistProfileChange(in)
	out := ArtistProfilePreview{Change: in, After: map[string]ArtistProfileField{}}
	if err != nil {
		return out, err
	}
	out.Before, err = readArtistProfile(ctx, tx, in.ArtistID)
	if err != nil {
		return out, err
	}
	for k, v := range out.Before.Fields {
		out.After[k] = v
	}
	for k, v := range in.Manual {
		out.After[k] = ArtistProfileField{Value: v, Origin: "manual"}
	}
	if len(in.Adopt) > 0 {
		if snapshot == nil || snapshot.Value.ID != in.SourceMBID {
			return out, ErrReleaseConflict
		}
		source, err := artistProfileSource(ctx, out.Before, *snapshot)
		if err != nil {
			return out, err
		}
		if source.EvidenceKey != in.SourceKey {
			return out, ErrReleaseConflict
		}
		// Cache hit status is transport metadata, not frozen source identity.
		source.Cached = false
		out.Source = &source
		for _, k := range in.Adopt {
			v := source.Values[k]
			if v == "" || !validProfileValue(k, v) {
				return out, ErrInvalidReleaseData
			}
			out.After[k] = ArtistProfileField{Value: v, Origin: "musicbrainz", AdoptedAt: source.FetchedAt}
		}
	}
	out.EvidenceKey, err = intentDigest(out)
	return out, err
}
func (s *Store) PreviewArtistProfile(ctx context.Context, in ArtistProfileChange, snapshot *musicbrainz.SourceResult[musicbrainz.CatalogArtist]) (ArtistProfilePreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ArtistProfilePreview{}, err
	}
	defer tx.Rollback()
	out, err := profilePreviewTx(ctx, tx, in, snapshot)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func (s *Store) ConfirmArtistProfile(ctx context.Context, in ArtistProfileChange, token, key string, snapshot *musicbrainz.SourceResult[musicbrainz.CatalogArtist]) (ArtistProfilePreview, error) {
	in, err := normalizeArtistProfileChange(in)
	if err != nil || !validBatchKey(key) || len(token) != 64 {
		return ArtistProfilePreview{}, ErrInvalidReleaseData
	}
	request, err := json.Marshal(in)
	if err != nil {
		return ArtistProfilePreview{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArtistProfilePreview{}, err
	}
	defer tx.Rollback()
	var priorRequest, priorToken, result string
	err = tx.QueryRowContext(ctx, "SELECT request_json,evidence_key,result_json FROM artist_profile_receipt WHERE request_key=?", key).Scan(&priorRequest, &priorToken, &result)
	if err == nil {
		var out ArtistProfilePreview
		if priorRequest != string(request) || priorToken != token {
			return out, ErrReleaseConflict
		}
		err = json.Unmarshal([]byte(result), &out)
		return out, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ArtistProfilePreview{}, err
	}
	out, err := profilePreviewTx(ctx, tx, in, snapshot)
	if err != nil {
		return out, err
	}
	if out.EvidenceKey != token {
		return out, ErrReleaseConflict
	}
	if out.After["name"].Value != out.Before.Fields["name"].Value {
		res, e := tx.ExecContext(ctx, "UPDATE artist SET name=? WHERE id=? AND name=?", out.After["name"].Value, in.ArtistID, out.Before.Fields["name"].Value)
		if e != nil {
			return out, e
		}
		if e = releaseUpdateResult(res); e != nil {
			return out, e
		}
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	for k := range in.Manual {
		v := out.After[k]
		v.AdoptedAt = stamp
		out.After[k] = v
	}
	for _, k := range in.Adopt {
		v := out.After[k]
		v.AdoptedAt = stamp
		out.After[k] = v
	}
	resultBytes, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	var sourceRaw any
	if snapshot != nil && len(in.Adopt) > 0 {
		raw, e := json.Marshal(snapshot.Value)
		if e != nil {
			return out, e
		}
		sourceRaw = string(raw)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO artist_profile_receipt(artist_id,request_key,evidence_key,request_json,result_json,source_json,confirmed_at) VALUES(?,?,?,?,?,?,?)", in.ArtistID, key, token, string(request), string(resultBytes), sourceRaw, stamp); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
