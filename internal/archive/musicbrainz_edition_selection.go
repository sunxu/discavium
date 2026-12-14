package archive

// MusicBrainzEditionOption 只表达服务端可无损采用的单值资料。
// 未知、混合介质及多厂牌/目录号不擅自折叠，完整原始资料仍在导入证据中。
type MusicBrainzEditionOption struct {
	Field string  `json:"field"`
	Value *string `json:"value"`
}

func musicBrainzEditionOptions(p MusicBrainzImportPreview) []MusicBrainzEditionOption {
	known := func(v *string) *string {
		if v == nil || !validReleaseText(*v) {
			return nil
		}
		return v
	}
	var medium *string
	for i, m := range p.Source.Media {
		v := known(m.Format)
		if v == nil || (i > 0 && (medium == nil || *medium != *v)) {
			medium = nil
			break
		}
		medium = v
	}
	return []MusicBrainzEditionOption{
		{"release_date", known(p.Release.Date)}, {"label", known(p.Release.Label)},
		{"catalog_number", known(p.Release.CatalogNumber)}, {"region", known(p.Source.Country)},
		{"barcode", known(p.Source.Barcode)}, {"medium", medium},
	}
}

// 只接受字段名，不接受客户端自报值。空选择不采用可选资料；标题和结构仍来自明确选择的发行。
func selectedMusicBrainzEdition(p MusicBrainzImportPreview, fields []string) (Release, ReleaseEditionDetails, error) {
	r := p.Release
	r.Date, r.Label, r.CatalogNumber = nil, nil, nil
	var d ReleaseEditionDetails
	options := make(map[string]*string)
	for _, v := range musicBrainzEditionOptions(p) {
		options[v.Field] = v.Value
	}
	for _, field := range fields {
		v := options[field]
		if v == nil {
			return Release{}, ReleaseEditionDetails{}, ErrInvalidReleaseData
		}
		delete(options, field) // 重复或未知字段均拒绝。
		switch field {
		case "release_date":
			r.Date = v
		case "label":
			r.Label = v
		case "catalog_number":
			r.CatalogNumber = v
		case "region":
			d.Region = v
		case "barcode":
			d.Barcode = v
		case "medium":
			d.Medium = v
		}
	}
	return r, d, nil
}

// 连续导入必须明确选择；与既有独立导入的缺省合同分离。
func explicitEditionFields(fields []string) *[]string {
	v := append([]string{}, fields...)
	return &v
}
