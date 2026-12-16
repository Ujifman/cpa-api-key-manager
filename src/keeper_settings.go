package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const settingsRoute = keeperRoute + "/settings"

type keeperSettings struct {
	Enabled        bool   `json:"enabled"`
	URL            string `json:"url"`
	Password       string `json:"password,omitempty"`
	UseEnvironment bool   `json:"useEnvironment,omitempty"`
}

func (g *guard) settingsFile() string {
	return filepath.Join(filepath.Dir(g.file), "keeper-settings.json")
}

func (g *guard) readSettings() (keeperSettings, error) {
	var cfg keeperSettings
	data, err := os.ReadFile(g.settingsFile())
	if errors.Is(err, os.ErrNotExist) {
		cfg.URL = strings.TrimSpace(os.Getenv("CPA_API_KEY_MANAGER_KEEPER_URL"))
		cfg.Enabled = cfg.URL != ""
		cfg.UseEnvironment = cfg.Enabled
		return cfg, nil
	}
	if err != nil || json.Unmarshal(data, &cfg) != nil {
		return keeperSettings{}, errors.New("Could not read keeper-settings.json")
	}
	return cfg, nil
}

// Never expose a password or accept a server-side file path from the browser.
func (g *guard) manageSettings(r managementRequest) managementResponse {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if active.Load() != g {
		return apiError(503, "Plugin stopped")
	}
	cfg, err := g.readSettings()
	if err != nil {
		return apiError(500, err.Error())
	}
	if r.Method == "PUT" {
		var change struct {
			Enabled  *bool   `json:"enabled"`
			URL      string  `json:"url"`
			Password *string `json:"password"`
		}
		dec := json.NewDecoder(bytes.NewReader(r.Body))
		dec.DisallowUnknownFields()
		if len(r.Body) > 16384 || !json.Valid(r.Body) || dec.Decode(&change) != nil || change.Enabled == nil {
			return apiError(400, "Check the Keeper settings")
		}
		address := strings.TrimSpace(change.URL)
		if *change.Enabled || address != "" {
			if _, err := newKeeperClient(address); err != nil {
				return apiError(400, err.Error())
			}
		}
		if address != cfg.URL {
			cfg.Password = ""
			cfg.UseEnvironment = false
		}
		cfg.URL = address
		cfg.Enabled = *change.Enabled
		if change.Password != nil {
			cfg.Password = *change.Password
			cfg.UseEnvironment = false
		}
		if saveJSON(g.settingsFile(), cfg) != nil {
			return apiError(500, "Could not save Keeper settings")
		}
		if old := g.keeper.Swap(nil); old != nil {
			old.cancel()
		}
		if g.subscribed && cfg.Enabled {
			k := startKeeper(g, filepath.Dir(g.file))
			g.keeper.Store(k)
			if k != nil {
				k.schedule()
			}
		}
	} else if r.Method != "GET" {
		return apiError(405, "Method not allowed")
	}
	// Hide invalid environment URLs, which could contain embedded credentials.
	if _, err := newKeeperClient(cfg.URL); err != nil {
		cfg.URL = ""
	}
	hasPassword := cfg.Password != "" || (cfg.environmentPassword() && (os.Getenv("CPA_API_KEY_MANAGER_KEEPER_PASSWORD_FILE") != "" || os.Getenv("CPA_API_KEY_MANAGER_KEEPER_PASSWORD") != ""))
	return apiJSON(200, map[string]any{
		"enabled": cfg.Enabled, "url": cfg.URL, "hasPassword": hasPassword,
		"restartRequired": cfg.Enabled && !g.subscribed,
		"dataDir":         filepath.Dir(g.file),
	})
}

func (cfg keeperSettings) environmentPassword() bool {
	return cfg.UseEnvironment && cfg.URL != "" && cfg.URL == strings.TrimSpace(os.Getenv("CPA_API_KEY_MANAGER_KEEPER_URL"))
}
