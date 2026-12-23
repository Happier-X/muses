package main

import "testing"

func TestLoadWebDavSettingsFromLibrary(t *testing.T) {
	testRoomLibrary(t)
	settings, err := loadWebDavSettings(t.Context(), "w")
	if err != nil {
		t.Fatal(err)
	}
	if settings.ID != "w" || settings.Name != "远程" || len(settings.Paths) != 1 || settings.Paths[0] != "隐藏" {
		t.Fatal(settings)
	}
	if _, err := loadWebDavSettings(t.Context(), "l"); err == nil || err.Error() != "找不到 WebDAV 音源" {
		t.Fatal(err)
	}
}
