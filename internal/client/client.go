// Package client is a small client for the Caravan HTTP API, used by the CLI.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CaravanOss/caravan/internal/reconcile"
	"github.com/CaravanOss/caravan/internal/version"
)

// Client talks to a Caravan agent.
type Client struct {
	base  string
	token string
	http  *http.Client
}

// New returns a client for the agent at addr.
func New(addr, token string) *Client {
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	return &Client{
		base:  strings.TrimRight(addr, "/"),
		token: token,
		http:  &http.Client{Timeout: 30 * time.Second},
	}
}

// Error is an error returned by the API.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "caravan-cli/"+version.Version)
	req.Header.Set("Accept", "application/json")
	if body != nil || method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach Caravan at %s: %w", c.base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error.Message == "" {
			e.Error.Message = resp.Status
		}
		return &Error{Status: resp.StatusCode, Code: e.Error.Code, Message: e.Error.Message}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Applications lists applications.
func (c *Client) Applications(ctx context.Context) ([]reconcile.Application, error) {
	var out struct {
		Applications []reconcile.Application `json:"applications"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/applications", nil, &out)
	return out.Applications, err
}

// Application returns one application.
func (c *Client) Application(ctx context.Context, name string) (reconcile.Application, error) {
	var out reconcile.Application
	err := c.do(ctx, http.MethodGet, "/api/v1/applications/"+url.PathEscape(name), nil, &out)
	return out, err
}

// History returns the operations of an application.
func (c *Client) History(ctx context.Context, name string) ([]reconcile.Operation, error) {
	var out struct {
		Operations []reconcile.Operation `json:"operations"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/applications/"+url.PathEscape(name)+"/history", nil, &out)
	return out.Operations, err
}

// Refresh queues a refresh.
func (c *Client) Refresh(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/applications/"+url.PathEscape(name)+"/refresh", struct{}{}, nil)
}

// Sync queues a sync and returns the operation ID.
func (c *Client) Sync(ctx context.Context, name string, req reconcile.SyncRequest) (string, error) {
	var out struct {
		OperationID string `json:"operationId"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/applications/"+url.PathEscape(name)+"/sync", req, &out)
	return out.OperationID, err
}

// Promote promotes the canaries of a job.
func (c *Client) Promote(ctx context.Context, name, job string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/applications/"+url.PathEscape(name)+"/jobs/"+url.PathEscape(job)+"/promote", struct{}{}, nil)
}
