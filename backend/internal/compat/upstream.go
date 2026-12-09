package compat

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Upstream 描述 new-api 主服务的运行时可观测信息。
type Upstream struct {
	Configured bool      `json:"configured"`
	Reachable  bool      `json:"reachable"`
	Version    string    `json:"version,omitempty"`
	SystemName string    `json:"system_name,omitempty"`
	StartTime  int64     `json:"start_time,omitempty"`
	LatencyMS  int64     `json:"latency_ms"`
	Error      string    `json:"error,omitempty"`
	CheckedAt  time.Time `json:"checked_at"`
}

var (
	upMu        sync.RWMutex
	upCached    *Upstream
	upFetchedAt time.Time
	upTTL       = 30 * time.Second
)

// ProbeUpstream 读取 new-api 的 /api/status（无需鉴权），用于展示上游版本。
// baseURL 为空表示未配置，直接返回 Configured=false，不发起请求。
func ProbeUpstream(baseURL string, timeout time.Duration) *Upstream {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return &Upstream{Configured: false, CheckedAt: time.Now()}
	}

	upMu.RLock()
	if upCached != nil && time.Since(upFetchedAt) < upTTL {
		v := *upCached
		upMu.RUnlock()
		return &v
	}
	upMu.RUnlock()

	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	started := time.Now()

	result := &Upstream{Configured: true, CheckedAt: started}

	req, err := http.NewRequest(http.MethodGet, baseURL+"/api/status", nil)
	if err != nil {
		result.Error = err.Error()
		return cacheUpstream(result)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		result.Error = err.Error()
		result.LatencyMS = time.Since(started).Milliseconds()
		return cacheUpstream(result)
	}
	defer resp.Body.Close()

	result.LatencyMS = time.Since(started).Milliseconds()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		result.Error = err.Error()
		return cacheUpstream(result)
	}
	if resp.StatusCode != http.StatusOK {
		result.Error = fmt.Sprintf("status endpoint returned HTTP %d", resp.StatusCode)
		return cacheUpstream(result)
	}

	// new-api 返回 {"success":true,"data":{...}}；部分反代/旧版直接返回 data 本身。
	var envelope struct {
		Success *bool `json:"success"`
		Data    *struct {
			Version    string `json:"version"`
			SystemName string `json:"system_name"`
			StartTime  int64  `json:"start_time"`
		} `json:"data"`
		Version    string `json:"version"`
		SystemName string `json:"system_name"`
		StartTime  int64  `json:"start_time"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		result.Error = "unable to parse /api/status payload: " + err.Error()
		return cacheUpstream(result)
	}

	if envelope.Data != nil {
		result.Version = envelope.Data.Version
		result.SystemName = envelope.Data.SystemName
		result.StartTime = envelope.Data.StartTime
	} else {
		result.Version = envelope.Version
		result.SystemName = envelope.SystemName
		result.StartTime = envelope.StartTime
	}
	result.Reachable = true
	return cacheUpstream(result)
}

// InvalidateUpstream 清空上游探测缓存。
func InvalidateUpstream() {
	upMu.Lock()
	upCached = nil
	upFetchedAt = time.Time{}
	upMu.Unlock()
}

func cacheUpstream(u *Upstream) *Upstream {
	upMu.Lock()
	upCached = u
	upFetchedAt = time.Now()
	upMu.Unlock()
	return u
}
