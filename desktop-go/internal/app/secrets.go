package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

const (
	liveAPIKeyService = "dev.icode.dive"
	liveAPIKeyName    = "live-api-key"
	maxLiveAPIKeyLen  = 8192
)

// SecretStore keeps the live provider API key out of settings.json and logs.
type SecretStore interface {
	HasLiveAPIKey() bool
	GetLiveAPIKey() (string, error)
	SetLiveAPIKey(key string) error
	ClearLiveAPIKey() error
}

// MyGoSecretStore keeps the key in the OS credential store (macOS Keychain,
// Windows Credential Manager, Linux Secret Service).
type MyGoSecretStore struct {
	service mygo.SecretsModule
}

func NewMyGoSecretStore() *MyGoSecretStore {
	return &MyGoSecretStore{service: mygo.Secrets.Service(liveAPIKeyService)}
}

func (s *MyGoSecretStore) HasLiveAPIKey() bool {
	key, err := s.GetLiveAPIKey()
	return err == nil && key != ""
}

func (s *MyGoSecretStore) GetLiveAPIKey() (string, error) {
	value, err := s.service.Get(liveAPIKeyName)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(value)), nil
}

func (s *MyGoSecretStore) SetLiveAPIKey(key string) error {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return errors.New("API key must not be empty")
	}
	if len(trimmed) > maxLiveAPIKeyLen {
		return errors.New("API key is too long")
	}
	return s.service.Set(liveAPIKeyName, []byte(trimmed))
}

func (s *MyGoSecretStore) ClearLiveAPIKey() error {
	err := s.service.Delete(liveAPIKeyName)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}

// MemorySecretStore is a deterministic store for tests and headless smoke runs.
type MemorySecretStore struct {
	mu  sync.Mutex
	key string
}

func (s *MemorySecretStore) HasLiveAPIKey() bool {
	key, _ := s.GetLiveAPIKey()
	return key != ""
}

func (s *MemorySecretStore) GetLiveAPIKey() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key, nil
}

func (s *MemorySecretStore) SetLiveAPIKey(key string) error {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return errors.New("API key must not be empty")
	}
	if len(trimmed) > maxLiveAPIKeyLen {
		return errors.New("API key is too long")
	}
	s.mu.Lock()
	s.key = trimmed
	s.mu.Unlock()
	return nil
}

func (s *MemorySecretStore) ClearLiveAPIKey() error {
	s.mu.Lock()
	s.key = ""
	s.mu.Unlock()
	return nil
}

// HasLegacyElectronSecret reports whether the Electron secrets.json file still
// contains a safeStorage-encrypted key. Electron safeStorage ciphertext is not
// directly portable to MyGo Secrets; the host must prompt for re-entry or add
// a migration step.
func HasLegacyElectronSecret(filePath string) (bool, error) {
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read legacy secrets file: %w", err)
	}
	var payload struct {
		LiveAPIKey *struct {
			Encrypted string `json:"encrypted"`
		} `json:"liveApiKey"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return false, nil
	}
	return payload.LiveAPIKey != nil && strings.TrimSpace(payload.LiveAPIKey.Encrypted) != "", nil
}
