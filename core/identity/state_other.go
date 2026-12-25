//go:build !windows && (!linux || android)

package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"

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

// NewEphemeralState 建立記憶體內裝置身分狀態，供非 Windows 平台於未接上平台金鑰庫前使用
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

func Load() (*State, error) {
	return nil, fmt.Errorf("identity.Load: %w", errors.ErrUnsupported)
}

func LoadPath(path string) (*State, error) {
	return nil, fmt.Errorf("identity.LoadPath: %w", errors.ErrUnsupported)
}

func (s *State) Save() error {
	if s.SaveHook != nil {
		return s.SaveHook(s)
	}
	if s.ephemeral || s.Path == "" {
		// 記憶體內狀態由平台層（例如 Android SecureStore）負責持久化，不寫入檔案
		return nil
	}
	return fmt.Errorf("identity.Save: %w", errors.ErrUnsupported)
}

func Lock() (func(), error) {
	return nil, fmt.Errorf("identity.Lock: %w", errors.ErrUnsupported)
}
