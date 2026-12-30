package labelstudio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (d *LabelStudioDriver) setAuthHeader(req *http.Request) error {
	d.authMu.RLock()
	mode := d.authMode
	d.authMu.RUnlock()

	switch mode {
	case authModePAT:
		token, err := d.getAccessToken()
		if err != nil {
			return fmt.Errorf("get access token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	default:
		// M25: 仅支持 PAT 模式（legacy Token 直连认证已删除）
		return fmt.Errorf("unsupported auth mode: %q", mode)
	}
	return nil
}

func (d *LabelStudioDriver) getAccessToken() (string, error) {
	d.authMu.RLock()
	if d.accessToken != "" && time.Now().Before(d.accessTokenExp.Add(-tokenRefreshMargin)) {
		token := d.accessToken
		d.authMu.RUnlock()
		return token, nil
	}
	d.authMu.RUnlock()

	d.authMu.Lock()
	defer d.authMu.Unlock()

	if d.accessToken != "" && time.Now().Before(d.accessTokenExp.Add(-tokenRefreshMargin)) {
		return d.accessToken, nil
	}

	pat, ok := d.config["ls_api_token"]
	if !ok || pat == nil {
		return "", fmt.Errorf("ls_api_token not configured")
	}

	refreshURL := strings.TrimRight(d.lsURL, "/") + "/api/token/refresh"
	body, jsonErr := json.Marshal(map[string]string{"refresh": fmt.Sprintf("%v", pat)})
	if jsonErr != nil {
		return "", fmt.Errorf("marshal refresh request: %w", jsonErr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "POST", refreshURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("refresh token request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("refresh token status %d: %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		Access string `json:"access"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode refresh response: %w", err)
	}

	if result.Access == "" {
		return "", fmt.Errorf("empty access token in refresh response")
	}

	d.accessToken = result.Access
	d.accessTokenExp = time.Now().Add(5 * time.Minute)

	d.log.Debugw("access token refreshed", "expiresAt", d.accessTokenExp)
	return d.accessToken, nil
}
