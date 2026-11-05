package gamedata

import (
	"io/fs"
	"testing"
)

func TestPetPortraitPaths(t *testing.T) {
	for _, tc := range []struct {
		name  string
		entry imageEntry
		files map[string]bool
		shiny bool
		want  string
	}{
		{"legacy", imageEntry{PS: "emoding"}, map[string]bool{"Pet256/JL_emoding.webp": true}, false, "Pet256/JL_emoding.webp"},
		{"raw", imageEntry{PS: "img_Com_DanBaoDan1_001_Res"}, map[string]bool{"Pet256/img_Com_DanBaoDan1_001_Res.webp": true}, false, "Pet256/img_Com_DanBaoDan1_001_Res.webp"},
		{"legacy shiny", imageEntry{PS: "emoding", SPS: "emoding_yise"}, map[string]bool{"Pet256/JL_emoding.webp": true, "Pet256/JL_emoding_yise.webp": true}, true, "Pet256/JL_emoding_yise.webp"},
		{"raw shiny", imageEntry{PS: "img_Com_DanBaoDan1_001_Res", SPS: "img_Com_DanBaoDan1_101_Res"}, map[string]bool{"Pet256/img_Com_DanBaoDan1_001_Res.webp": true, "Pet256/img_Com_DanBaoDan1_101_Res.webp": true}, true, "Pet256/img_Com_DanBaoDan1_101_Res.webp"},
		{"missing shiny", imageEntry{PS: "img_Com_DanBaoDan1_001_Res", SPS: "img_Com_DanBaoDan1_101_Res"}, map[string]bool{"Pet256/img_Com_DanBaoDan1_001_Res.webp": true}, true, "Pet256/img_Com_DanBaoDan1_001_Res.webp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &DB{images: map[string]imageEntry{"1": tc.entry}, imgFiles: tc.files}
			if got := db.PetImageByBase(1, tc.shiny).PortraitSmall; got != tc.want {
				t.Fatalf("portrait = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestS5PetImagesEmbedded(t *testing.T) {
	db, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint32{3801, 3802, 3808, 3814, 5066, 5067} {
		for _, shiny := range []bool{false, true} {
			img := db.PetImageByBase(id, shiny)
			for _, path := range []string{img.Head, img.BigHead, img.PortraitSmall} {
				if _, err := fs.Stat(ImageFS(), path); err != nil {
					t.Errorf("pet %d shiny=%v image %q: %v", id, shiny, path, err)
				}
			}
		}
	}
}
