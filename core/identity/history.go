package identity

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const MaxHistory = 100
const MaxWallpaperBytes = 64 * 1024

// SavedComputer is stored inside the user's DPAPI-encrypted state, including
// credentials and the wallpaper thumbnail. IDs are scoped to their server.
type SavedComputer struct {
	Server        string `json:"server"`
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	Password      string `json:"password,omitempty"`
	PublicKey     []byte `json:"public_key,omitempty"`
	Wallpaper     []byte `json:"wallpaper,omitempty"`
	LastConnected int64  `json:"last_connected"`
	AllowAI       bool   `json:"allow_ai,omitempty"`
}

func (c SavedComputer) Validate() error {
	if len(c.ID) != 10 || strings.Trim(c.ID, "0123456789") != "" || c.Server == "" {
		return fmt.Errorf("電腦 ID 或伺服器無效")
	}
	if len(c.PublicKey) != 0 && len(c.PublicKey) != 32 {
		return fmt.Errorf("目標主機身分公鑰長度無效")
	}
	if !utf8.ValidString(c.Name) || !utf8.ValidString(c.Password) || strings.ContainsRune(c.Name, 0) || strings.ContainsRune(c.Password, 0) || utf8.RuneCountInString(c.Name) > 80 || utf8.RuneCountInString(c.Password) > 64 || len(c.Wallpaper) > MaxWallpaperBytes {
		return fmt.Errorf("名稱、密碼或桌布超過限制")
	}
	return nil
}

func (s *State) SavedComputers(server string) []SavedComputer {
	var out []SavedComputer
	for _, c := range s.History {
		if c.Server == server {
			c.PublicKey = slices.Clone(c.PublicKey)
			c.Wallpaper = slices.Clone(c.Wallpaper)
			out = append(out, c)
		}
	}
	return out
}

func (s *State) SaveComputer(c SavedComputer) error {
	if err := c.Validate(); err != nil {
		return err
	}
	before := s.History
	c.PublicKey = slices.Clone(c.PublicKey)
	c.Wallpaper = slices.Clone(c.Wallpaper)
	next := []SavedComputer{c}
	for _, old := range before {
		if old.Server != c.Server || old.ID != c.ID {
			next = append(next, old)
		}
	}
	slices.SortStableFunc(next, func(a, b SavedComputer) int {
		if a.LastConnected > b.LastConnected {
			return -1
		}
		if a.LastConnected < b.LastConnected {
			return 1
		}
		return 0
	})
	s.History = next[:min(len(next), MaxHistory)]
	if err := s.Save(); err != nil {
		s.History = before
		return err
	}
	return nil
}

func (s *State) RemoveComputer(server, id string) error {
	before := s.History
	s.History = slices.DeleteFunc(slices.Clone(before), func(c SavedComputer) bool { return c.Server == server && c.ID == id })
	if err := s.Save(); err != nil {
		s.History = before
		return err
	}
	return nil
}
