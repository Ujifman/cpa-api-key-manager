package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

const route = "/plugins/cpa-api-key-manager/keys"
const keeperRoute = "/plugins/cpa-api-key-manager/keeper"

const logo = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="7" fill="#3016a5"/><path fill="white" fill-rule="evenodd" d="M16 2.5 21 5.3v6L17.4 13v9H20v2.5h-2.6V26H20v2.4h-2.6V30h-2.8V13L11 11.3v-6ZM18 8a2 2 0 1 0-4 0 2 2 0 1 0 4 0"/><path stroke="white" fill="none" stroke-width="2" stroke-linejoin="round" d="m9 12-5 4.5L9 21m14-9 5 4.5-5 4.5"/></svg>`

//go:embed ui.html
var page []byte

// Release builds set this from the Git tag using -ldflags -X.
var pluginVersion = "0.0.0-dev"

var active atomic.Pointer[guard]

var lifecycle sync.Mutex

func pluginShutdown() {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if g := active.Swap(nil); g != nil {
		if k := g.keeper.Load(); k != nil {
			k.cancel()
		}
	}
}

func pluginCall(method string, raw json.RawMessage) (any, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		lifecycle.Lock()
		defer lifecycle.Unlock()
		if active.Load() == nil {
			config := cpaConfigPath()
			dir, err := dataDirectory(config, raw)
			// Keep the exclusive provider registered on failure. A guard
			// without a policy map denies requests until storage is fixed.
			g := &guard{}
			if err == nil && os.MkdirAll(dir, 0700) == nil {
				g = openGuard(config, filepath.Join(dir, "state.json"))
				k := startKeeper(g, dir)
				g.keeper.Store(k)
				g.subscribed = k != nil && k.client != nil
			}
			active.Store(g)
		}
		caps := map[string]bool{"frontend_auth_provider": true, "frontend_auth_provider_exclusive": true, "frontend_auth_provider_omit_body": true, "management_api": true}
		if active.Load().subscribed {
			caps["usage_plugin"] = true
		}
		return map[string]any{"schema_version": 13,
			"metadata": map[string]string{
				"Name": "Api Key Manager", "Version": pluginVersion, "Author": "Ujifman",
				"GitHubRepository": "https://github.com/Ujifman/cpa-api-key-manager",
				"Logo":             "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(logo)),
				"Description":      "Client key management, access and persistent labels",
			},
			"capabilities": caps}, nil
	case "usage.handle":
		if g := active.Load(); g != nil {
			if k := g.keeper.Load(); k != nil {
				k.observe(raw)
			}
		}
		return nil, nil
	case "plugin.quiesce":
		pluginShutdown()
		return nil, nil
	case "frontend_auth.identifier":
		return map[string]string{"identifier": "cpa-api-key-manager"}, nil
	case "frontend_auth.authenticate":
		var r request
		g := active.Load()
		if g == nil || json.Unmarshal(raw, &r) != nil {
			return deny(503), nil
		}
		return g.authenticate(r), nil
	case "management.register":
		return map[string]any{
			"routes": []map[string]string{
				{"Method": "GET", "Path": route}, {"Method": "PUT", "Path": route},
				{"Method": "GET", "Path": settingsRoute}, {"Method": "PUT", "Path": settingsRoute},
				{"Method": "GET", "Path": keeperRoute}, {"Method": "POST", "Path": keeperRoute},
			},
			"resources": []map[string]string{{"Path": "/ui", "Menu": "Api Key Manager", "Description": "Manage client key access and labels"}}}, nil
	case "management.handle":
		var r managementRequest
		if json.Unmarshal(raw, &r) != nil {
			return apiError(400, "Invalid request"), nil
		}
		if r.Method == "GET" && (r.Path == "/ui" || r.Path == "/v0/resource/plugins/cpa-api-key-manager/ui") {
			if g := active.Load(); g != nil && g.keeper.Load() != nil {
				return response(200, "text/html; charset=utf-8", bytes.Replace(page, []byte(`<html lang="en">`), []byte(`<html lang="en" data-keeper>`), 1)), nil
			}
			return response(200, "text/html; charset=utf-8", page), nil
		}
		g := active.Load()
		if g == nil {
			return apiError(503, "Plugin stopped"), nil
		}
		if g.file == "" {
			return apiError(503, "Check the CPA configuration and plugin data directory"), nil
		}
		switch r.Path {
		case route, "/v0/management" + route:
			return g.manage(r), nil
		case keeperRoute, "/v0/management" + keeperRoute:
			return g.keeper.Load().status(r.Method), nil
		case settingsRoute, "/v0/management" + settingsRoute:
			return g.manageSettings(r), nil
		}
		return apiError(404, "Not found"), nil
	}
	return nil, errors.ErrUnsupported
}

type managementRequest struct {
	Method, Path string
	Body         []byte
}
type managementResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

func response(code int, content string, body []byte) managementResponse {
	return managementResponse{code, http.Header{"Content-Type": {content}, "Cache-Control": {"no-store"}, "X-Content-Type-Options": {"nosniff"}}, body}
}
func apiJSON(code int, v any) managementResponse {
	b, err := json.Marshal(v)
	if err != nil {
		return apiError(500, "Response error")
	}
	return response(code, "application/json; charset=utf-8", b)
}
func apiError(code int, msg string) managementResponse {
	return apiJSON(code, map[string]string{"error": msg})
}
