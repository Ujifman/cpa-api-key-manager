package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"
)

const keeperProvider = "plugin:cpa-api-key-manager:cpa-api-key-manager"

type keeperClient struct {
	password       string
	useEnvironment bool
	base           string
	http           *http.Client
}

func newKeeperClient(base string) (*keeperClient, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" ||
		!(u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return nil, errors.New("Укажите URL Keeper с HTTPS или локальный HTTP")
	}
	jar, _ := cookiejar.New(nil)
	return &keeperClient{base: strings.TrimRight(base, "/") + "/api/v1", http: &http.Client{
		Timeout: 12 * time.Second, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

var errLogin = errors.New("Проверьте пароль Keeper")

// Never include remote response bodies, credentials or URLs in management errors.
func (c *keeperClient) call(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return errors.New("Ошибка запроса Keeper")
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return errors.New("Проверьте URL Keeper")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CPA-Usage-Keeper-Request", "fetch")
	res, err := c.http.Do(req)
	if err != nil {
		return errors.New("Keeper недоступен")
	}
	defer res.Body.Close()
	if res.StatusCode == 401 {
		return errLogin
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("Keeper ответил HTTP %d", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out); err != nil {
		return errors.New("Некорректный или слишком большой ответ Keeper")
	}
	return nil
}

type keeperRow struct {
	ID, AccessProvider, SourceType, KeyAlias string
}

func (c *keeperClient) identities(ctx context.Context) (map[string]string, error) {
	var result struct{ Items []keeperRow }
	const path = "/usage/api-keys"
	err := c.call(ctx, "GET", path, nil, &result)
	if errors.Is(err, errLogin) {
		password := c.password
		if c.useEnvironment {
			password = os.Getenv("CPA_KEY_GUARD_KEEPER_PASSWORD")
			if path := os.Getenv("CPA_KEY_GUARD_KEEPER_PASSWORD_FILE"); path != "" {
				data, e := os.ReadFile(path)
				if e != nil {
					return nil, errors.New("Не удалось прочитать файл пароля Keeper")
				}
				password = strings.TrimRight(string(data), "\r\n")
			}
		}
		if password == "" {
			return nil, errLogin
		}
		if err = c.call(ctx, "POST", "/auth/login", map[string]string{"password": password}, nil); err == nil {
			err = c.call(ctx, "GET", path, nil, &result)
		}
	}
	if err != nil {
		return nil, err
	}
	aliases := make(map[string]string)
	for _, row := range result.Items {
		if row.SourceType == "plugin" && row.AccessProvider == keeperProvider && validID(row.ID) {
			aliases[row.ID] = row.KeyAlias
		}
	}
	return aliases, nil
}

func validID(s string) bool {
	return len(s) > 0 && len(s) <= 19 && s[0] != '0' && strings.Trim(s, "0123456789") == ""
}

type keeperEvent struct {
	Execution string `json:"execution_id"`
	ID        string `json:"cpa_api_key_id"`
}

// Only the export carries both execution_id and cpa_api_key_id. Five hours is
// Keeper's shortest rolling window. Discard unrelated fields during decoding.
func (c *keeperClient) events(ctx context.Context) ([]keeperEvent, error) {
	var result struct{ Events []keeperEvent }
	err := c.call(ctx, "GET", "/usage/events/export?format=json&range=5h", nil, &result)
	return result.Events, err
}

func (c *keeperClient) patch(ctx context.Context, id, label string) error {
	var row keeperRow
	if err := c.call(ctx, "PATCH", "/usage/api-keys/"+id, map[string]string{"keyAlias": label}, &row); err != nil {
		return err
	}
	if row.ID != id || row.KeyAlias != label || row.AccessProvider != keeperProvider || row.SourceType != "plugin" {
		return errors.New("Keeper не подтвердил подпись")
	}
	return nil
}
