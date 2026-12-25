package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultBackendAddr  = "http://127.0.0.1:8888"
	actionShowAllStream = 0
	backendRequestOK    = 200
)

type BackendClient struct {
	baseURL string
	token   string
	http    *http.Client
}

func NewBackendClient(baseURL, token string) *BackendClient {
	if baseURL == "" {
		baseURL = defaultBackendAddr
	}
	return &BackendClient{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 5 * time.Second},
	}
}

func (c *BackendClient) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("backend %s 不可达: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("backend %s 返回 HTTP %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *BackendClient) Health(ctx context.Context) (HealthResult, error) {
	var out HealthResult
	if err := c.get(ctx, "/healthz", &out); err != nil {
		return HealthResult{}, err
	}
	return out, nil
}

func (c *BackendClient) Metrics(ctx context.Context) (MetricsResult, error) {
	var out MetricsResult
	if err := c.get(ctx, "/metrics", &out); err != nil {
		return MetricsResult{}, err
	}
	return out, nil
}

type streamManageResponse struct {
	Code  int          `json:"code"`
	Msg   string       `json:"msg"`
	Datas []StreamInfo `json:"datas"`
}

func (c *BackendClient) ListStreams(ctx context.Context) ([]StreamInfo, error) {
	if c.token == "" {
		return nil, fmt.Errorf("未配置 STREAMLET_ADMIN_TOKEN：list_streams 需要管理凭证，请先通过 /admin/login 获取 token 并注入环境变量")
	}
	form := url.Values{}
	form.Set("action_code", fmt.Sprintf("%d", actionShowAllStream))
	form.Set("action_token", c.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/admin/stream/manage", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("backend /admin/stream/manage 不可达: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("backend /admin/stream/manage 返回 HTTP %d", resp.StatusCode)
	}
	var out streamManageResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("解析流列表响应失败: %w", err)
	}
	if out.Code != backendRequestOK {
		return nil, fmt.Errorf("流列表请求被拒绝: code=%d msg=%s", out.Code, out.Msg)
	}
	return out.Datas, nil
}
