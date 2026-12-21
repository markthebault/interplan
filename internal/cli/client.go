package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/markthebault/interplan/internal/protocol"
)

type apiClient struct {
	base string
	http *http.Client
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
	return newAPIClientForHost("127.0.0.1", port)
}

func newAPIClientForHost(host string, port int) apiClient {
	return apiClient{
		base: "http://" + host + ":" + strconv.Itoa(port),
		http: &http.Client{Timeout: 5 * time.Second},
	}
}

func (c apiClient) checkHealth() (protocol.HealthResponse, bool, error) {
	resp, err := c.http.Get(c.base + "/health")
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

func (c apiClient) open(file string, reopen bool, publicHost string) (protocol.SessionResponse, int, error) {
	body, _ := json.Marshal(protocol.SessionRequest{File: file, Reopen: reopen, PublicHost: publicHost})
	var out protocol.SessionResponse
	status, err := c.doJSON(http.MethodPost, c.base+"/api/sessions", body, &out)
	return out, status, err
}

func (c apiClient) poll(file string, timeout time.Duration, takeover bool) (protocol.PollResponse, error) {
	values := url.Values{"file": []string{file}}
	if timeout > 0 {
		values.Set("timeoutMs", strconv.Itoa(int(timeout/time.Millisecond)))
		c.http.Timeout = timeout + 5*time.Second
	} else {
		c.http.Timeout = 0
	}
	if takeover {
		values.Set("takeover", "true")
	}
	var out protocol.PollResponse
	_, err := c.doJSON(http.MethodGet, c.base+"/api/poll?"+values.Encode(), nil, &out)
	return out, err
}

func (c apiClient) end(file string) (protocol.SessionResponse, error) {
	body, _ := json.Marshal(map[string]string{"file": file, "ended_by": "agent"})
	var out protocol.SessionResponse
	_, err := c.doJSON(http.MethodPost, c.base+"/api/end", body, &out)
	return out, err
}

func (c apiClient) agentReply(file, message string) error {
	body, _ := json.Marshal(map[string]string{"file": file, "message": message})
	_, err := c.doJSON(http.MethodPost, c.base+"/api/agent-reply", body, nil)
	return err
}

func (c apiClient) shutdown(token string) error {
	headers := map[string]string{}
	if token != "" {
		headers["X-Interplan-Token"] = token
	}
	_, err := c.doJSONWithHeaders(http.MethodPost, c.base+"/shutdown", nil, headers, nil)
	return err
}

func (c apiClient) doJSON(method, endpoint string, body []byte, out any) (int, error) {
	return c.doJSONWithHeaders(method, endpoint, body, nil, out)
}

func (c apiClient) doJSONWithHeaders(method, endpoint string, body []byte, headers map[string]string, out any) (int, error) {
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, endpoint, reader)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}

	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		unmarshalErr := json.Unmarshal(raw, out)
		if resp.StatusCode < 400 && unmarshalErr != nil {
			return resp.StatusCode, unmarshalErr
		}
	}

	if resp.StatusCode >= 400 {
		return resp.StatusCode, parseAPIError(resp.StatusCode, resp.Status, raw)
	}
	return resp.StatusCode, nil
}

func parseAPIError(statusCode int, status string, raw []byte) error {
	var body protocol.ErrorResponse
	if len(bytes.TrimSpace(raw)) > 0 && json.Unmarshal(raw, &body) == nil {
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
	}
}
