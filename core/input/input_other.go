//go:build !windows

package input

// MasterOverride 在非 Windows 平台無實體鍵鼠巨集覆寫狀態
type MasterOverride struct{}

var globalOverride = &MasterOverride{}

func GetMasterOverride() *MasterOverride {
	return globalOverride
}

func (m *MasterOverride) IsOverridden() bool { return false }

func (m *MasterOverride) SetRemoteConnected(connected bool) {}

func CurrentCursorShape() string { return "" }

func ValidAppCommand(command int) bool { return command >= 1 && command <= 54 }
