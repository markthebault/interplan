package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
)

const (
	defaultRequestTimeout = 5 * time.Second
	serverTokenHeader     = "X-Interplan-Token"
)

type apiClient struct {
	base  string
	token string
	http  *http.Client
}

type APIError struct {
	StatusCode int
	Status     string
	Code       string
	Kind       string
	Message    string
}

func (e *APIError) Error() string {
	msg := strings.TrimSpace(e.Message)
	if msg == "" {
		switch e.Code {
		case "LISTENER_ACTIVE":
			msg = "another poll listener is already active; pass --takeover to replace it"
		case "LISTENER_REPLACED":
			msg = "poll listener was replaced by another caller"
		case "SESSION_ENDED":
			msg = "session has already ended"
		}
	}
	if e.Code != "" && msg != "" {
		return fmt.Sprintf("%s: %s", e.Code, msg)
	}
	if msg != "" {
		return msg
	}
	if e.Code != "" {
		return fmt.Sprintf("%s (server returned %s)", e.Code, e.Status)
	}
	if e.Kind != "" {
		return fmt.Sprintf("%s (server returned %s)", e.Kind, e.Status)
	}
	return fmt.Sprintf("server returned %s", e.Status)
}

func newAPIClient(port int) apiClient {
	return newAPIClientWithToken("127.0.0.1", port, loadServerToken(port))
}

func newAPIClientForHost(host string, port int) apiClient {
	return newAPIClientWithToken(host, port, "")
}

func newAPIClientWithToken(host string, port int, token string) apiClient {
	return apiClient{
		base:  "http://" + net.JoinHostPort(host, strconv.Itoa(port)),
		token: token,
		http:  &http.Client{},
	}
}

func (c apiClient) httpClient() *http.Client {
	if c.http != nil {
		return c.http
	}
	return http.DefaultClient
}

func (c apiClient) checkHealth() (protocol.HealthResponse, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultRequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/health", nil)
	if err != nil {
		return protocol.HealthResponse{}, false, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return protocol.HealthResponse{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return protocol.HealthResponse{}, true, fmt.Errorf("unexpected /health status: %s", resp.Status)
	}
	var body protocol.HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return protocol.HealthResponse{}, true, err
	}
	return body, true, nil
}

func (c apiClient) health() bool {
	body, reachable, err := c.checkHealth()
	return reachable && err == nil && body.OK && body.Name == "interplan" && body.ProtocolVersion >= 2
}

func (c apiClient) listSessions() (protocol.SessionListResponse, error) {
	var out protocol.SessionListResponse
	_, err := c.doJSON(http.MethodGet, c.base+"/api/sessions", nil, &out)
	return out, err
}

func (c apiClient) open(file string, reopen bool, publicHost string) (protocol.SessionResponse, int, error) {
	body, err := json.Marshal(protocol.SessionRequest{File: file, Reopen: reopen, PublicHost: publicHost})
	if err != nil {
		return protocol.SessionResponse{}, 0, err
	}
	var out protocol.SessionResponse
	status, err := c.doJSON(http.MethodPost, c.base+"/api/sessions", body, &out)
	return out, status, err
}

func (c apiClient) poll(file string, timeout time.Duration, takeover bool) (protocol.PollResponse, error) {
	values := url.Values{"file": []string{file}}
	ctx := context.Background()
	var cancel context.CancelFunc
	if timeout > 0 {
		values.Set("timeoutMs", strconv.Itoa(int(timeout/time.Millisecond)))
		ctx, cancel = context.WithTimeout(ctx, timeout+5*time.Second)
		defer cancel()
	}
	if takeover {
		values.Set("takeover", "true")
	}
	var out protocol.PollResponse
	_, err := c.doJSONWithContext(ctx, http.MethodGet, c.base+"/api/poll?"+values.Encode(), nil, nil, &out)
	return out, err
}

func (c apiClient) end(file string) (protocol.SessionResponse, error) {
	body, err := json.Marshal(map[string]string{"file": file, "ended_by": "agent"})
	if err != nil {
		return protocol.SessionResponse{}, err
	}
	var out protocol.SessionResponse
	_, err = c.doJSON(http.MethodPost, c.base+"/api/end", body, &out)
	return out, err
}

func (c apiClient) agentReply(file, message string) error {
	body, err := json.Marshal(map[string]string{"file": file, "message": message})
	if err != nil {
		return err
	}
	_, err = c.doJSON(http.MethodPost, c.base+"/api/agent-reply", body, nil)
	return err
}

func (c apiClient) shutdown(token string) error {
	headers := map[string]string{}
	if token != "" {
		headers[serverTokenHeader] = token
	}
	_, err := c.doJSONWithHeaders(http.MethodPost, c.base+"/shutdown", nil, headers, nil)
	return err
}

func (c apiClient) doJSON(method, endpoint string, body []byte, out any) (int, error) {
	return c.doJSONWithHeaders(method, endpoint, body, nil, out)
}

func (c apiClient) doJSONWithHeaders(method, endpoint string, body []byte, headers map[string]string, out any) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultRequestTimeout)
	defer cancel()
	return c.doJSONWithContext(ctx, method, endpoint, body, headers, out)
}

func (c apiClient) doJSONWithContext(ctx context.Context, method, endpoint string, body []byte, headers map[string]string, out any) (int, error) {
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set(serverTokenHeader, c.token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}

	trimmed := bytes.TrimSpace(raw)
	if resp.StatusCode >= 400 {
		if out != nil && len(trimmed) > 0 {
			_ = json.Unmarshal(trimmed, out)
		}
		return resp.StatusCode, parseAPIError(resp.StatusCode, resp.Status, raw)
	}

	if out != nil {
		if len(trimmed) == 0 {
			return resp.StatusCode, errors.New("empty response body from server")
		}
		if err := json.Unmarshal(trimmed, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func parseAPIError(statusCode int, status string, raw []byte) error {
	trimmed := strings.TrimSpace(string(raw))
	var body protocol.ErrorResponse
	if trimmed != "" && json.Unmarshal(raw, &body) == nil {
		if body.Code != "" || body.Message != "" || body.Error != "" {
			return &APIError{
				StatusCode: statusCode,
				Status:     status,
				Code:       body.Code,
				Kind:       body.Error,
				Message:    body.Message,
			}
		}
	}
	return &APIError{
		StatusCode: statusCode,
		Status:     status,
		Message:    trimmed,
	}
}
