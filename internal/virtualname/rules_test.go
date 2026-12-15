package virtualname

import "testing"

func TestFrozenNamingPresets(t *testing.T) {
	values := Values{"album_artist.name": "五月天", "album.title": "第二人生", "release.title": "第二人生",
		"release.year": int64(2011), "release.edition": "明日版", "release.catalog_number": "123",
		"disc.number": int64(2), "disc.is_multi": true, "track.number": int64(3), "track.title": "星空"}
	for _, tc := range []struct {
		id, release, disc, track string
	}{
		{"simple", "五月天/第二人生", "Disc 02", "03 - 星空.flac"},
		{"year", "五月天/2011 - 第二人生 [明日版]", "Disc 02", "03 - 星空.flac"},
		{"collector", "五月天/第二人生/第二人生 [明日版] [123]", "Disc 02", "03 - 星空.flac"},
		{"flat", "五月天/第二人生", "", "02-03 - 星空.flac"},
		{"artistflat", "五月天 - 第二人生", "Disc 02", "03 - 星空.flac"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			p, err := Preset(tc.id)
			if err != nil {
				t.Fatal(err)
			}
			r, err := CompileRules(p)
			if err != nil {
				t.Fatal(err)
			}
			a, e := r.ReleasePath(values)
			d, f := r.DiscComponent(values)
			n, g := r.TrackComponent(values)
			if e != nil || f != nil || g != nil || a != tc.release || d != tc.disc || n != tc.track {
				t.Fatal(a, d, n, e, f, g)
			}
		})
	}
	p, _ := Preset("simple")
	r, err := CompileRules(p)
	if err != nil {
		t.Fatal(err)
	}
	delete(values, "disc.is_multi")
	if d, err := r.DiscComponent(values); d != "Disc 02" || err != nil {
		t.Fatal("未知结构被推定单碟", d, err)
	}
	values["disc.is_multi"] = false
	if d, err := r.DiscComponent(values); d != "" || err != nil {
		t.Fatal("单碟未平铺", d, err)
	}
	values["track.is_hidden"] = true
	if n, err := r.TrackComponent(values); n != "00 - HTOA.flac" || err != nil {
		t.Fatal(n, err)
	}
	p.Layout = "flat"
	p.DiscTemplate = "{track.title}"
	if _, err = CompileRules(p); err == nil {
		t.Fatal("平铺不能跳过碟模板静态校验")
	}
	for _, field := range []string{"audio.sample_rate", "release.country", "album.original_year"} {
		p, _ = Preset("simple")
		p.ReleaseTemplate = "{" + field + "}"
		if _, err := CompileRules(p); err == nil {
			t.Fatal("未经核实字段被接受", field)
		}
	}
}
