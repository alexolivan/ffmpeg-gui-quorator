package control

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/election"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
)

// Client calls the daemon's local Unix Domain Socket control API.
type Client struct {
	socketPath string
	httpClient *http.Client
}

// NewClient constructs a control Client bound to socketPath.
func NewClient(socketPath string) *Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
	}
	return &Client{
		socketPath: socketPath,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   5 * time.Second,
		},
	}
}

// Status queries GET /v1/status.
func (c *Client) Status(ctx context.Context) (StatusResponse, error) {
	var out StatusResponse
	err := c.doJSON(ctx, http.MethodGet, "/v1/status", nil, &out)
	return out, err
}

// Events queries GET /v1/events.
func (c *Client) Events(ctx context.Context, limit int) ([]election.VoterEvent, error) {
	var out []election.VoterEvent
	path := fmt.Sprintf("/v1/events?limit=%d", limit)
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// Endpoints queries GET /v1/endpoints.
func (c *Client) Endpoints(ctx context.Context) (EndpointsResponse, error) {
	var out EndpointsResponse
	err := c.doJSON(ctx, http.MethodGet, "/v1/endpoints", nil, &out)
	return out, err
}

// ListTokens queries GET /v1/tokens.
func (c *Client) ListTokens(ctx context.Context) ([]store.TokenView, error) {
	var out []store.TokenView
	err := c.doJSON(ctx, http.MethodGet, "/v1/tokens", nil, &out)
	return out, err
}

// CreateToken calls POST /v1/tokens.
func (c *Client) CreateToken(ctx context.Context, alias, endpoint string) (CreateTokenResponse, error) {
	var out CreateTokenResponse
	err := c.doJSON(ctx, http.MethodPost, "/v1/tokens", CreateTokenRequest{
		Alias:    alias,
		Endpoint: endpoint,
	}, &out)
	return out, err
}

// SetTokenStatus calls PATCH /v1/tokens/{id}/status.
func (c *Client) SetTokenStatus(ctx context.Context, tokenID, status string) (store.TokenView, error) {
	var out store.TokenView
	path := "/v1/tokens/" + url.PathEscape(tokenID) + "/status"
	err := c.doJSON(ctx, http.MethodPatch, path, SetTokenStatusRequest{Status: status}, &out)
	return out, err
}

// DeleteToken calls DELETE /v1/tokens/{id}.
func (c *Client) DeleteToken(ctx context.Context, tokenID string) error {
	path := "/v1/tokens/" + url.PathEscape(tokenID)
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil)
}

// ReleaseLease calls POST /v1/leases/{triggerKey}/release.
func (c *Client) ReleaseLease(ctx context.Context, triggerKey string) (ReleaseLeaseResponse, error) {
	var out ReleaseLeaseResponse
	path := "/v1/leases/" + url.PathEscape(triggerKey) + "/release"
	err := c.doJSON(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// Reload calls POST /v1/reload.
func (c *Client) Reload(ctx context.Context) (ReloadResponse, error) {
	var out ReloadResponse
	err := c.doJSON(ctx, http.MethodPost, "/v1/reload", nil, &out)
	return out, err
}

// Announce calls POST /v1/announce.
func (c *Client) Announce(ctx context.Context) (AnnounceResponse, error) {
	var out AnnounceResponse
	err := c.doJSON(ctx, http.MethodPost, "/v1/announce", nil, &out)
	return out, err
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, dst any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errMap map[string]string
		if json.Unmarshal(rawResp, &errMap) == nil && errMap["detail"] != "" {
			return fmt.Errorf("control API HTTP %d: %s", resp.StatusCode, errMap["detail"])
		}
		return fmt.Errorf("control API HTTP %d", resp.StatusCode)
	}
	if dst != nil && len(rawResp) > 0 {
		if err := json.Unmarshal(rawResp, dst); err != nil {
			return err
		}
	}
	return nil
}
