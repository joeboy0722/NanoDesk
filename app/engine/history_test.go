package engine

import (
	"kvm/core/identity"
	"path/filepath"
	"testing"
)

func TestRememberSuccessfulCredentialsAndWallpaper(t *testing.T) {
	s, err := identity.LoadPath(filepath.Join(t.TempDir(), "state.bin"))
	if err != nil {
		t.Fatal(err)
	}
	s.Settings.Server = "https://a.test"
	e, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	password := "successful-password"
	if err = e.RememberComputer(s.Settings.Server, "1234567890", &password); err != nil {
		t.Fatal(err)
	}
	c := e.History()[0]
	c.Name = "工作室"
	if err = e.UpdateComputer(c); err != nil {
		t.Fatal(err)
	}
	if err = e.RememberWallpaper(c.Server, c.ID, []byte("old-wallpaper")); err != nil {
		t.Fatal(err)
	}
	if err = e.RememberComputer(c.Server, c.ID, nil); err != nil {
		t.Fatal(err)
	}
	got := e.History()
	if len(got) != 1 || got[0].Password != password || got[0].Name != "工作室" || string(got[0].Wallpaper) != "old-wallpaper" {
		t.Fatal("reconnect lost saved metadata")
	}
	if err = e.RememberWallpaper(c.Server, c.ID, []byte("new-wallpaper")); err != nil {
		t.Fatal(err)
	}
	if string(e.History()[0].Wallpaper) != "new-wallpaper" {
		t.Fatal("wallpaper did not refresh")
	}
	c = e.History()[0]
	c.Password = ""
	if err = e.UpdateComputer(c); err != nil {
		t.Fatal(err)
	}
	if e.History()[0].Password != "" {
		t.Fatal("password not cleared")
	}
	if err = e.RemoveComputer(c.ID); err != nil {
		t.Fatal(err)
	}
	if err = e.RememberWallpaper(c.Server, c.ID, []byte("late-response")); err != nil || len(e.History()) != 0 {
		t.Fatal("late wallpaper resurrected removed history")
	}
}
