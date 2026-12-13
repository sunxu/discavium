package archive

import (
	"errors"
	"github.com/sunxu/discavium/internal/musicbrainz"
	"reflect"
	"testing"
)

func editionPtr(v string) *string { return &v }
func TestMusicBrainzEditionSelection(t *testing.T) {
	p := MusicBrainzImportPreview{Release: Release{Title: "Album", Date: editionPtr("2020-02"), Label: editionPtr("Label"), CatalogNumber: editionPtr("000A")}, Source: musicbrainz.Release{Country: editionPtr("JP"), Barcode: editionPtr("001234"), Media: []musicbrainz.Medium{{Format: editionPtr("CD")}, {Format: editionPtr("CD")}}}}
	t.Run("empty", func(t *testing.T) {
		r, d, e := selectedMusicBrainzEdition(p, nil)
		if e != nil || !reflect.DeepEqual(r, Release{Title: "Album"}) || !reflect.DeepEqual(d, ReleaseEditionDetails{}) {
			t.Fatal(r, d, e)
		}
	})
	t.Run("explicit", func(t *testing.T) {
		r, d, e := selectedMusicBrainzEdition(p, []string{"release_date", "catalog_number", "region", "barcode", "medium"})
		if e != nil || r.Label != nil || *r.Date != "2020-02" || *r.CatalogNumber != "000A" || *d.Region != "JP" || *d.Barcode != "001234" || *d.Medium != "CD" {
			t.Fatal(r, d, e)
		}
	})
	t.Run("reject_unknown_duplicate", func(t *testing.T) {
		for _, f := range [][]string{{"invalid"}, {"barcode", "barcode"}} {
			if _, _, e := selectedMusicBrainzEdition(p, f); !errors.Is(e, ErrInvalidReleaseData) {
				t.Fatal(f, e)
			}
		}
	})
	t.Run("unknown_and_mixed_medium", func(t *testing.T) {
		for _, formats := range [][]musicbrainz.Medium{nil, {{Format: nil}}, {{Format: editionPtr("CD")}, {Format: editionPtr("DVD")}}} {
			q := p
			q.Source.Media = formats
			if _, _, e := selectedMusicBrainzEdition(q, []string{"medium"}); !errors.Is(e, ErrInvalidReleaseData) {
				t.Fatal(formats, e)
			}
		}
	})
	t.Run("blank_and_multivalue", func(t *testing.T) {
		q := p
		q.Release.Label = nil
		q.Release.CatalogNumber = nil
		q.Source.Barcode = editionPtr(" ")
		for _, f := range []string{"label", "catalog_number", "barcode"} {
			if _, _, e := selectedMusicBrainzEdition(q, []string{f}); !errors.Is(e, ErrInvalidReleaseData) {
				t.Fatal(f, e)
			}
		}
	})
	t.Run("source_unchanged", func(t *testing.T) {
		_, _, _ = selectedMusicBrainzEdition(p, []string{"barcode"})
		if *p.Release.Date != "2020-02" || *p.Source.Barcode != "001234" {
			t.Fatal(p)
		}
	})
	t.Run("explicit_empty_not_nil", func(t *testing.T) {
		if v := explicitEditionFields(nil); v == nil || *v == nil || len(*v) != 0 {
			t.Fatal(v)
		}
	})
}
