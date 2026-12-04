package engine

import (
	"fmt"
	"kvm/core/identity"
	"time"
)

func (e *Engine) History() []identity.SavedComputer {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state.SavedComputers(e.state.Settings.Server)
}

func (e *Engine) UpdateComputer(c identity.SavedComputer) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c.Server != e.state.Settings.Server {
		return fmt.Errorf("伺服器已變更，請重新編輯連線紀錄")
	}
	return e.state.SaveComputer(c)
}

func (e *Engine) RemoveComputer(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state.RemoveComputer(e.state.Settings.Server, id)
}

func (e *Engine) RememberComputer(server, id string, password *string) error {
	return e.RememberComputerWithKey(server, id, password, nil)
}

func (e *Engine) RememberComputerWithKey(server, id string, password *string, pubKey []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := identity.SavedComputer{Server: server, ID: id}
	for _, old := range e.state.History {
		if old.Server == server && old.ID == id {
			c = old
			break
		}
	}
	if password != nil {
		c.Password = *password
	}
	if len(pubKey) == 32 {
		c.PublicKey = append([]byte(nil), pubKey...)
	}
	c.LastConnected = time.Now().UnixNano()
	return e.state.SaveComputer(c)
}

func (e *Engine) PeerPublicKey(sid string) []byte {
	e.mu.Lock()
	p := e.peers[sid]
	e.mu.Unlock()
	if p == nil {
		return nil
	}
	return append([]byte(nil), p.remotePub...)
}

func (e *Engine) RememberWallpaper(server, id string, data []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.state.History {
		if c.Server == server && c.ID == id {
			c.Wallpaper = append([]byte(nil), data...)
			return e.state.SaveComputer(c)
		}
	}
	return nil
}
