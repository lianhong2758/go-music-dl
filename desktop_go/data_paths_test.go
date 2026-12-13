package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopPaths(t *testing.T) {
	for _, tc := range []struct{ name, settings, cookies, favorites string }{
		{"defaults", "", "", ""},
		{"overrides", "custom/settings.db", filepath.Join(t.TempDir(), "cookies.json"), "legacy/favorites.db"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launch, config := t.TempDir(), t.TempDir()
			t.Chdir(launch)
			t.Setenv("APPDATA", config)
			t.Setenv("XDG_CONFIG_HOME", config)
			t.Setenv("HOME", config)
			t.Setenv("MUSIC_DL_CONFIG_DB", tc.settings)
			t.Setenv("MUSIC_DL_COOKIE_FILE", tc.cookies)
			t.Setenv("MUSIC_DL_FAVORITES_DB", tc.favorites)
			root, err := os.UserConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "music-dl")
			want := map[string]string{
				"MUSIC_DL_CONFIG_DB":    filepath.Join(dir, "data", "settings.db"),
				"MUSIC_DL_COOKIE_FILE":  filepath.Join(dir, "data", "cookies.json"),
				"MUSIC_DL_FAVORITES_DB": "",
			}
			if tc.settings != "" {
				want["MUSIC_DL_CONFIG_DB"] = filepath.Join(launch, tc.settings)
				want["MUSIC_DL_COOKIE_FILE"] = tc.cookies
				want["MUSIC_DL_FAVORITES_DB"] = filepath.Join(launch, tc.favorites)
			}
			got, err := prepareDesktopDataDir()
			if err != nil {
				t.Fatal(err)
			}
			if cwd, err := os.Getwd(); err != nil || cwd != dir || got != dir {
				t.Fatalf("dir=%q cwd=%q want %q: %v", got, cwd, dir, err)
			}
			for key, path := range want {
				if v := os.Getenv(key); v != path {
					t.Errorf("%s=%q want %q", key, v, path)
				}
			}
		})
	}
}
