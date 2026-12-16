package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
)

const route = "/plugins/key-guard/keys"

const shield = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="9" fill="#285ad8"/><path transform="translate(4 4)" d="M12 2 3.5 5.5V11q0 7 8.5 11 8.5-4 8.5-11V5.5Z M8 12l3 3 5-6" fill="none" stroke="white" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"/></svg>`

//go:embed ui.html
var page []byte
var active atomic.Pointer[guard]

func pluginShutdown() { active.Store(nil) }

func pluginCall(method string, raw json.RawMessage) (any, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		if active.Load() == nil {
			config := os.Getenv("KEY_GUARD_CONFIG")
			if config == "" {
				config = "config.yaml"
			}
			dir := os.Getenv("CPA_KEY_GUARD_DATA")
			if dir == "" {
				dir = os.Getenv("KEY_GUARD_DATA_DIR")
			}
			if dir == "" {
				dir = "plugins/data/key-guard"
			}
			active.CompareAndSwap(nil, openGuard(config, filepath.Join(dir, "state.json")))
		}
		return map[string]any{"schema_version": 13,
			"metadata": map[string]string{
				"Name": "Key Guard", "Version": "0.2.0", "Author": "Ujifman",
				"GitHubRepository": "https://github.com/Ujifman/cpa-key-guard",
				"Logo":             "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(shield)),
				"Description":      "Client key management, access and persistent labels",
			},
			"capabilities": map[string]bool{"frontend_auth_provider": true, "frontend_auth_provider_exclusive": true, "frontend_auth_provider_omit_body": true, "management_api": true}}, nil
	case "plugin.quiesce":
		pluginShutdown()
		return nil, nil
	case "frontend_auth.identifier":
		return map[string]string{"identifier": "key-guard"}, nil
	case "frontend_auth.authenticate":
		var r request
		g := active.Load()
		if g == nil || json.Unmarshal(raw, &r) != nil {
			return deny(503), nil
		}
		return g.authenticate(r), nil
	case "management.register":
		return map[string]any{
			"routes":    []map[string]string{{"Method": "GET", "Path": route}, {"Method": "PUT", "Path": route}},
			"resources": []map[string]string{{"Path": "/ui", "Menu": "Key Guard", "Description": "Доступ и подписи клиентских ключей"}}}, nil
	case "management.handle":
		var r managementRequest
		if json.Unmarshal(raw, &r) != nil {
			return apiError(400, "Некорректный запрос"), nil
		}
		if r.Method == "GET" && (r.Path == "/ui" || r.Path == "/v0/resource/plugins/key-guard/ui") {
			return response(200, "text/html; charset=utf-8", page), nil
		}
		if r.Path != route && r.Path != "/v0/management"+route {
			return apiError(404, "Не найдено"), nil
		}
		g := active.Load()
		if g == nil {
			return apiError(503, "Плагин остановлен"), nil
		}
		return g.manage(r), nil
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
		return apiError(500, "Ошибка ответа")
	}
	return response(code, "application/json; charset=utf-8", b)
}
func apiError(code int, msg string) managementResponse {
	return apiJSON(code, map[string]string{"error": msg})
}
