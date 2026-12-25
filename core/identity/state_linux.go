//go:build linux && !android

package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"kvm/core/appprofile"
)

type Settings struct {
	EmbeddedCA             string `json:"-"`
	ServerLocked           bool   `json:"-"`
	RelayOnly              bool   `json:"relay_only"`
	RelayTLSOnly           bool   `json:"relay_tls_only"`
	Server                 string `json:"server"`
	CAFile                 string `json:"ca_file,omitempty"`
	AccessKey              string `json:"access_key,omitempty"`
	Unattended             bool   `json:"unattended"`
	ViewPassword           string `json:"view_password,omitempty"`
	StandardPassword       string `json:"standard_password,omitempty"`
	AdminPassword          string `json:"admin_password,omitempty"`
	UploadGiB              int64  `json:"upload_gib"`
	Clipboard              bool   `json:"clipboard"`
	FullRemoteAuth         bool   `json:"full_remote_auth"`
	MCPAutoResumeHeartbeat bool   `json:"mcp_auto_resume_heartbeat"`
	GlobalMCPPort          int    `json:"global_mcp_port,omitempty"`
	GlobalMCPToken         string `json:"global_mcp_token,omitempty"`
	SessionMCPPort         int    `json:"session_mcp_port,omitempty"`
	SessionMCPToken        string `json:"session_mcp_token,omitempty"`
}

type State struct {
	Private       ed25519.PrivateKey `json:"private"`
	LastID        string             `json:"last_id"`
	Settings      Settings           `json:"settings"`
	History       []SavedComputer    `json:"history,omitempty"`
	Path          string             `json:"-"`
	SaveHook      func(*State) error `json:"-"`
	ephemeral     bool
	profile       *appprofile.Profile
	baseServer    string
	baseCAFile    string
	baseAccessKey string
}

// NewEphemeralState 建立記憶體內裝置身分狀態，供測試或自訂儲存流程使用。
func NewEphemeralState(priv ed25519.PrivateKey, settings Settings) (*State, error) {
	if len(priv) != ed25519.PrivateKeySize {
		var err error
		_, priv, err = ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
	}
	if settings.UploadGiB == 0 {
		settings.UploadGiB = 1
	}
	return &State{
		Private:   priv,
		Settings:  settings,
		ephemeral: true,
	}, nil
}

func (s *State) ApplyProfile(p appprofile.Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if s.profile == nil {
		s.baseServer, s.baseCAFile, s.baseAccessKey = s.Settings.Server, s.Settings.CAFile, s.Settings.AccessKey
	}
	s.profile = &p
	s.Settings = s.EnforceProfile(s.Settings)
	return nil
}

func (s *State) EnforceProfile(settings Settings) Settings {
	settings.EmbeddedCA, settings.ServerLocked = "", false
	if s.profile != nil {
		settings.Server, settings.CAFile = s.profile.Server, ""
		settings.EmbeddedCA, settings.ServerLocked = s.profile.CAPEM, true
		if s.profile.AccessKey != "" {
			settings.AccessKey = s.profile.AccessKey
		}
	}
	return settings
}

func defaultStateDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "nanodesk"), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "nanodesk"), nil
}

// Load 從預設使用者設定目錄載入 Linux 裝置身分與設定。
func Load() (*State, error) {
	dir, err := defaultStateDir()
	if err != nil {
		return nil, err
	}
	return LoadPath(filepath.Join(dir, "state.json"))
}

// LoadPath 從指定 JSON 檔案載入裝置身分與設定；若不存在則自動產生 Ed25519 金鑰並寫入。
func LoadPath(path string) (*State, error) {
	s := &State{
		Path: path,
		Settings: Settings{
			UploadGiB:      1,
			Clipboard:      true,
			GlobalMCPPort:  27910,
			SessionMCPPort: 27911,
		},
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if _, s.Private, err = ed25519.GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
		if err = s.Save(); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	if len(s.Private) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("invalid device key")
	}
	if s.Settings.UploadGiB == 0 {
		s.Settings.UploadGiB = 1
	}
	if s.Settings.GlobalMCPPort == 0 {
		s.Settings.GlobalMCPPort = 27910
	}
	if s.Settings.SessionMCPPort == 0 {
		s.Settings.SessionMCPPort = 27911
	}
	return s, nil
}

// Save 以 0600 權限原子寫入裝置身分與設定。
func (s *State) Save() error {
	if s.SaveHook != nil {
		return s.SaveHook(s)
	}
	if s.ephemeral || s.Path == "" {
		return nil
	}
	persisted := *s
	if s.profile != nil {
		persisted.Settings.Server, persisted.Settings.CAFile, persisted.Settings.AccessKey = s.baseServer, s.baseCAFile, s.baseAccessKey
	}
	b, err := json.MarshalIndent(&persisted, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := f.Name()
	defer os.Remove(tmpName)
	if err := f.Chmod(0600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(b); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmpName, s.Path)
}

// Lock 使用 flock 確保同一設定目錄僅有一個 NanoDesk 執行個體。
func Lock() (func(), error) {
	dir, err := defaultStateDir()
	if err != nil {
		return nil, err
	}
	return LockPath(filepath.Join(dir, "nanodesk.lock"))
}

// LockPath 使用 flock 鎖定指定路徑。
func LockPath(lockFile string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(lockFile), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockFile, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("NanoDesk 已經在執行中 (%s)", lockFile)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
