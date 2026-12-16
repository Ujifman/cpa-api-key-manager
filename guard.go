package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

type policy struct {
	Label    string `json:"label"`
	Disabled bool   `json:"disabled"`
}
type entry struct {
	ID   string `json:"id"`
	Mask string `json:"mask"`
	policy
}
type guard struct {
	keeper       atomic.Pointer[keeperSync]
	subscribed   bool
	mu           sync.Mutex
	config, file string
	policies     map[string]policy
	lastHash     [32]byte
	keys         map[string]string
	order        []string
}

func fingerprint(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

func openGuard(config, file string) *guard {
	g := &guard{config: config, file: file}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		g.policies = make(map[string]policy)
	} else if err == nil {
		var saved map[string]policy
		if json.Unmarshal(data, &saved) == nil {
			g.policies = saved
		}
	}
	return g
}

// Read the authoritative file on each request. Parse only on changes.
func (g *guard) refresh() bool {
	if g.policies == nil {
		return false
	}
	data, err := os.ReadFile(g.config)
	if err != nil {
		return false
	}
	hash := sha256.Sum256(data)
	if g.keys != nil && g.lastHash == hash {
		return true
	}
	var cfg struct {
		Access struct {
			Keys yaml.Node `yaml:"api-keys"`
		} `yaml:"access"`
		Legacy yaml.Node `yaml:"api-keys"`
	}
	if yaml.Unmarshal(data, &cfg) != nil {
		return false
	}
	node := cfg.Access.Keys
	if node.Kind == 0 && cfg.Legacy.Kind == yaml.SequenceNode {
		node = cfg.Legacy
	}
	var keys []string
	if node.Kind != yaml.SequenceNode || node.Decode(&keys) != nil {
		return false
	}
	g.keys = make(map[string]string)
	g.order = nil
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		id := fingerprint(key)
		if _, ok := g.keys[id]; ok {
			continue
		}
		mask := "••••"
		if r := []rune(key); len(r) > 10 {
			mask += string(r[len(r)-4:])
		}
		g.keys[id] = mask
		g.order = append(g.order, id)
	}
	g.lastHash = hash
	return true
}

type request struct {
	Headers http.Header
	Query   url.Values
}
type decision struct {
	Authenticated  bool
	Principal      string
	Metadata       map[string]string
	DenyStatusCode int
	DenyMessage    string
}

func deny(code int) decision { return decision{DenyStatusCode: code, DenyMessage: "Access denied"} }

func (g *guard) authenticate(r request) decision {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.refresh() {
		return deny(503)
	}
	auth := r.Headers.Get("Authorization")
	if scheme, value, ok := strings.Cut(auth, " "); ok && strings.EqualFold(scheme, "Bearer") {
		auth = strings.TrimSpace(value)
	}
	for _, c := range []struct{ key, source string }{
		{auth, "authorization"}, {r.Headers.Get("X-Goog-Api-Key"), "x-goog-api-key"},
		{r.Headers.Get("X-Api-Key"), "x-api-key"}, {r.Query.Get("key"), "query-key"}, {r.Query.Get("auth_token"), "query-auth-token"},
	} {
		if c.key == "" {
			continue
		}
		id := fingerprint(c.key)
		if _, ok := g.keys[id]; !ok {
			continue
		}
		if g.policies[id].Disabled {
			return deny(403)
		}
		return decision{Authenticated: true, Principal: c.key, Metadata: map[string]string{"source": c.source}}
	}
	return deny(401)
}

func (g *guard) save(next map[string]policy) error {
	if err := saveJSON(g.file, next); err != nil {
		return err
	}
	g.policies = next
	return nil
}

func saveJSON(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".guard-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

type change struct {
	ID       string  `json:"id"`
	Label    *string `json:"label"`
	Disabled *bool   `json:"disabled"`
}

func (g *guard) manage(r managementRequest) managementResponse {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.refresh() {
		return apiError(503, "Проверьте конфигурацию CPA и файл состояния")
	}
	switch r.Method {
	case "GET":
		list := make([]entry, 0, len(g.order))
		for _, id := range g.order {
			list = append(list, entry{id, g.keys[id], g.policies[id]})
		}
		return apiJSON(200, list)
	case "PUT":
		var patch change
		dec := json.NewDecoder(bytes.NewReader(r.Body))
		dec.DisallowUnknownFields()
		if !json.Valid(r.Body) || dec.Decode(&patch) != nil || (patch.Disabled == nil) == (patch.Label == nil) {
			return apiError(400, "Измените одно поле")
		}
		if _, ok := g.keys[patch.ID]; !ok {
			return apiError(404, "Ключ не найден")
		}
		p := g.policies[patch.ID]
		if patch.Label != nil {
			p.Label = strings.TrimSpace(*patch.Label)
			if len([]rune(p.Label)) > 160 {
				return apiError(400, "Подпись длиннее 160 символов")
			}
		} else {
			p.Disabled = *patch.Disabled
		}
		next := maps.Clone(g.policies)
		if p == (policy{}) {
			delete(next, patch.ID)
		} else {
			next[patch.ID] = p
		}
		if g.save(next) != nil {
			return apiError(500, "Не удалось сохранить изменения")
		}
		if k := g.keeper.Load(); patch.Label != nil && k != nil {
			k.schedule()
		}
		return apiJSON(200, entry{patch.ID, g.keys[patch.ID], p})
	default:
		return apiError(405, "Недопустимый метод")
	}
}
