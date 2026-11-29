package identity

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptedHistoryScopedAndPersistent(t *testing.T) {
	s, err := LoadPath(filepath.Join(t.TempDir(), "state.bin"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []SavedComputer{
		{Server: "https://a.test", ID: "1234567890", Name: "工作電腦", Password: "private-history-password", Wallpaper: []byte("wallpaper-private"), LastConnected: 1},
		{Server: "https://b.test", ID: "1234567890", Name: "另一台電腦", Password: "other-password", LastConnected: 2},
	} {
		if err = s.SaveComputer(c); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-history-password", "wallpaper-private", "工作電腦", "1234567890"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("history leaked plaintext")
		}
	}
	loaded, err := LoadPath(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	h := loaded.SavedComputers("https://a.test")
	if len(h) != 1 || h[0].Password != "private-history-password" || h[0].Name != "工作電腦" || string(h[0].Wallpaper) != "wallpaper-private" {
		t.Fatal("history did not round trip")
	}
	h[0].Wallpaper[0] = 'x'
	if loaded.SavedComputers("https://a.test")[0].Wallpaper[0] == 'x' {
		t.Fatal("history snapshot aliases saved bytes")
	}
	c := loaded.SavedComputers("https://a.test")[0]
	c.Password = ""
	c.Name = "重新命名"
	if err = loaded.SaveComputer(c); err != nil {
		t.Fatal(err)
	}
	if len(loaded.History) != 2 || loaded.SavedComputers(c.Server)[0].Password != "" {
		t.Fatal("edit duplicated entry or failed to clear password")
	}
	if err = loaded.RemoveComputer(c.Server, c.ID); err != nil {
		t.Fatal(err)
	}
	if len(loaded.SavedComputers(c.Server)) != 0 || len(loaded.SavedComputers("https://b.test")) != 1 {
		t.Fatal("remove crossed server boundary")
	}
}

func TestHistoryBoundsAndFailedSaveRollback(t *testing.T) {
	s, err := LoadPath(filepath.Join(t.TempDir(), "state.bin"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxHistory; i++ {
		s.History = append(s.History, SavedComputer{Server: "https://a.test", ID: fmt.Sprintf("%010d", i), LastConnected: int64(i)})
	}
	c := SavedComputer{Server: "https://a.test", ID: "9999999999", LastConnected: 1000}
	if err = s.SaveComputer(c); err != nil {
		t.Fatal(err)
	}
	if len(s.History) != MaxHistory || s.History[0].ID != c.ID || s.History[len(s.History)-1].LastConnected != 1 {
		t.Fatal("history bound/order incorrect")
	}
	c.ID = "bad-id"
	if s.SaveComputer(c) == nil {
		t.Fatal("invalid ID accepted")
	}
	c.ID = "8888888888"
	c.Wallpaper = make([]byte, MaxWallpaperBytes+1)
	if s.SaveComputer(c) == nil {
		t.Fatal("oversized wallpaper accepted")
	}
	c.Wallpaper = nil
	s.Path = t.TempDir() // Replacing a directory with a state file must fail.
	if s.SaveComputer(c) == nil || s.History[0].ID != "9999999999" {
		t.Fatal("failed save changed history")
	}
	if s.RemoveComputer("https://a.test", "9999999999") == nil || s.History[0].ID != "9999999999" {
		t.Fatal("failed removal changed history")
	}
}
