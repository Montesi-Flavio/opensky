package approval

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// GrantsFile is the grants file name inside the data directory.
const GrantsFile = "approval_grants.json"

// Grant is a standing "always allow" for one kind of action (a tool name such
// as click or type) in one application, identified by its process name. Only
// ordinary review approvals can be granted: sensitive and destructive actions
// still ask every time (see policy.Decision.Grantable).
type Grant struct {
	ID         string    `json:"id"`
	Tool       string    `json:"tool"`
	App        string    `json:"app"`
	Title      string    `json:"title,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt,omitzero"`
	Uses       int       `json:"uses,omitempty"`
}

// GrantStore keeps grants in memory and, when path is set, in a JSON file
// written atomically after every change.
type GrantStore struct {
	mu     sync.Mutex
	path   string
	grants []Grant
}

// NormalizeApp is the key an application is granted under: its executable
// base name, lowercased ("hrclient.exe").
func NormalizeApp(app string) string {
	app = strings.TrimSpace(app)
	if i := strings.LastIndexAny(app, `\/`); i >= 0 {
		app = app[i+1:]
	}
	return strings.ToLower(app)
}

// OpenGrantStore loads the grants saved at path; a missing file is an empty
// store. An empty path keeps grants in memory only.
func OpenGrantStore(path string) (*GrantStore, error) {
	s := &GrantStore{path: path}
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var saved struct {
		Grants []Grant `json:"grants"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return s, err
	}
	for _, g := range saved.Grants {
		g.Tool = strings.TrimSpace(g.Tool)
		g.App = NormalizeApp(g.App)
		if g.ID != "" && g.Tool != "" && g.App != "" {
			s.grants = append(s.grants, g)
		}
	}
	return s, nil
}

// Lookup reports the grant allowing tool in app, and records its use.
func (s *GrantStore) Lookup(tool, app string) (Grant, bool) {
	if s == nil {
		return Grant{}, false
	}
	tool, app = strings.TrimSpace(tool), NormalizeApp(app)
	if tool == "" || app == "" {
		return Grant{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.grants {
		if s.grants[i].Tool == tool && s.grants[i].App == app {
			s.grants[i].Uses++
			s.grants[i].LastUsedAt = time.Now().UTC()
			_ = s.saveLocked()
			return s.grants[i], true
		}
	}
	return Grant{}, false
}

// Add grants tool in app (title is the window title shown to the user) and
// returns the grant; an existing grant is returned unchanged.
func (s *GrantStore) Add(tool, app, title string) (Grant, error) {
	tool, app = strings.TrimSpace(tool), NormalizeApp(app)
	if tool == "" || app == "" {
		return Grant{}, errors.New("grant needs a tool and an application")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.grants {
		if g.Tool == tool && g.App == app {
			return g, nil
		}
	}
	g := Grant{ID: newGrantID(), Tool: tool, App: app, Title: strings.TrimSpace(title), CreatedAt: time.Now().UTC()}
	s.grants = append(s.grants, g)
	if err := s.saveLocked(); err != nil {
		s.grants = s.grants[:len(s.grants)-1]
		return Grant{}, err
	}
	return g, nil
}

// List returns the grants, newest first.
func (s *GrantStore) List() []Grant {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	out := append([]Grant(nil), s.grants...)
	s.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// Revoke removes the grant with id, or every grant when id is empty. It
// reports how many were removed.
func (s *GrantStore) Revoke(id string) (int, error) {
	if s == nil {
		return 0, nil
	}
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.grants[:0:0]
	for _, g := range s.grants {
		if id != "" && g.ID != id {
			kept = append(kept, g)
		}
	}
	removed := len(s.grants) - len(kept)
	if removed == 0 {
		return 0, nil
	}
	previous := s.grants
	s.grants = kept
	if err := s.saveLocked(); err != nil {
		s.grants = previous
		return 0, err
	}
	return removed, nil
}

func (s *GrantStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(struct {
		Grants []Grant `json:"grants"`
	}{Grants: append([]Grant{}, s.grants...)}, "", "  ")
	if err != nil {
		return err
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, s.path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

func newGrantID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "grant_" + hex.EncodeToString(b[:])
}
