package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

const key = "client-secret-012345"

func TestDataDirectory(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("CPA_API_KEY_MANAGER_CONFIG", "")
	write(t, "config.yaml", "plugins: {}")
	t.Cleanup(pluginShutdown)
	for _, tc := range []struct{ current, want string }{
		{"", "plugins/data/api-key-manager"},
		{"custom data", "custom data"},
	} {
		t.Setenv("CPA_API_KEY_MANAGER_DATA_DIR", tc.current)
		pluginShutdown()
		if _, err := pluginCall("plugin.register", nil); err != nil {
			t.Fatal(err)
		}
		if got := active.Load().file; got != filepath.Join(root, tc.want, "state.json") {
			t.Fatalf("unexpected state file %q for %+v", got, tc)
		}
	}
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T) *guard {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	write(t, path, "access:\n  api-keys: ["+key+", second]")
	return openGuard(path, filepath.Join(dir, "state.json"))
}
func auth(g *guard, k string) decision {
	return g.authenticate(request{Headers: http.Header{"Authorization": {"Bearer " + k}}})
}
func patch(t *testing.T, g *guard, s string, want int) {
	t.Helper()
	r := g.manage(managementRequest{Method: "PUT", Body: []byte(`{"id":"` + fingerprint(key) + `",` + s + `}`)})
	if r.StatusCode != want {
		t.Fatalf("status %d: %s", r.StatusCode, r.Body)
	}
}
func TestPersistence(t *testing.T) {
	g := fixture(t)
	patch(t, g, `"disabled":true`, 200)
	patch(t, g, `"label":"Отдел"`, 200)
	g = openGuard(g.config, g.file)
	if auth(g, key).DenyStatusCode != 403 || !auth(g, "second").Authenticated {
		t.Fatal("isolation")
	}
	data, err := os.ReadFile(g.file)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{data, g.manage(managementRequest{Method: "GET"}).Body} {
		if bytes.Contains(b, []byte(key)) || !bytes.Contains(b, []byte("Отдел")) {
			t.Fatal("secret or missing label")
		}
	}
	patch(t, g, `"label":"Новая"`, 200)
	patch(t, g, `"label":""`, 200)
	if g.policies[fingerprint(key)].Label != "" || auth(g, key).Authenticated {
		t.Fatal("clear")
	}
	patch(t, g, `"disabled":false`, 200)
	if !auth(g, key).Authenticated {
		t.Fatal("resume")
	}
}
func TestConfig(t *testing.T) {
	g := fixture(t)
	if !auth(g, key).Authenticated || auth(g, "unknown").Authenticated {
		t.Fatal("initial")
	}
	write(t, g.config, "api-keys: ["+key+"]\naccess: {api-keys: []}")
	if auth(g, key).Authenticated {
		t.Fatal("deleted")
	}
	patch(t, g, `"disabled":false`, 404)
	write(t, g.config, "api-keys: ["+key+"]")
	if !auth(g, key).Authenticated {
		t.Fatal("legacy")
	}
	write(t, g.config, "[")
	if auth(g, key).DenyStatusCode != 503 {
		t.Fatal("bad config")
	}
}
func TestFailure(t *testing.T) {
	g := fixture(t)
	patch(t, g, `"disabled":true`, 200)
	patch(t, g, `"disabled":false,"label":"x"`, 400)
	path := g.file
	g.file = filepath.Join(path, "invalid")
	patch(t, g, `"disabled":false`, 500)
	if auth(g, key).Authenticated {
		t.Fatal("failed write reopened key")
	}
	write(t, path, "{")
	if auth(openGuard(g.config, path), key).DenyStatusCode != 503 {
		t.Fatal("bad state")
	}
}
