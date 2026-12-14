package archive

import "testing"

func TestFixedSourceParts(t *testing.T) {
	one, two, zero := int64(1), int64(2), int64(0)
	normal := FixedSourcePart{LinkID: 1, ArchiveLinkID: 1, Start: 0, End: 100}
	a := FixedSourcePart{LinkID: 2, ArchiveLinkID: 1, Start: 50, End: 100, CUEConfirmation: &one, CUENumber: &two, Position: &zero, GroupParts: 2}
	b := FixedSourcePart{LinkID: 3, ArchiveLinkID: 1, Start: 0, End: 50, CUEConfirmation: &one, CUENumber: &two, Position: &one, GroupParts: 2}
	for _, tt := range []struct {
		name  string
		parts []FixedSourcePart
		want  bool
	}{
		{"ordinary", []FixedSourcePart{normal}, true},
		{"composite", []FixedSourcePart{a, b}, true},
		{"empty", nil, false},
		{"ambiguous ordinary", []FixedSourcePart{normal, normal}, false},
		{"partial composite", []FixedSourcePart{a}, false},
		{"second part alone", []FixedSourcePart{b}, false},
		{"wrong order", []FixedSourcePart{b, a}, false},
		{"independent mixed", []FixedSourcePart{normal, a, b}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := validFixedSourceParts(tt.parts); got != tt.want {
				t.Fatal(got, tt.want)
			}
		})
	}
	wrong := b
	wrong.CUEConfirmation = &two
	if validFixedSourceParts([]FixedSourcePart{a, wrong}) {
		t.Fatal("不同确认的物理关系被合并")
	}
	wrong = b
	wrong.ArchiveLinkID++
	if validFixedSourceParts([]FixedSourcePart{a, wrong}) {
		t.Fatal("不同归属的物理关系被合并")
	}
}
