package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const requestTimeout = time.Minute

// tool is what the server says about one of its tools.
type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	ReadOnly    bool            `json:"readOnly"`
}

// manifest is everything the bridge knows about a server.
type manifest struct {
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Tools        []tool `json:"tools"`
}

// serverError is a refusal of the server, in its own words.
type serverError struct {
	status  int
	code    string
	message string
}

func (e *serverError) Error() string {
	if e.code == "" {
		return e.message
	}
	return e.code + ": " + e.message
}

// refused tells whether the token no longer works.
func refused(err error) bool {
	var failure *serverError
	return errors.As(err, &failure) && (failure.status == http.StatusUnauthorized || failure.status == http.StatusForbidden)
}

// server is the only one this bridge talks to.
type server struct {
	base   string
	token  string
	client *http.Client
}

func newServer(base, token string) *server {
	return &server{base: base, token: token, client: &http.Client{
		// A redirect could carry the token somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("the server tried to redirect") },
	}}
}

// serverAddress checks an address and removes its last slash. It refuses any
// where the token would not be safe.
func serverAddress(value string) (string, error) {
	address, err := url.Parse(value)
	if err != nil || address.Host == "" {
		return "", errors.New("BRIDGE_URL must be the address of the server")
	}
	host := address.Hostname()
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	// The token travels in every request: never in the clear beyond this computer.
	if address.Scheme != "https" && !(address.Scheme == "http" && local) {
		return "", errors.New("BRIDGE_URL must use https")
	}
	if address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return "", errors.New("BRIDGE_URL must be a plain address")
	}
	return strings.TrimSuffix(address.String(), "/"), nil
}

func (s *server) manifest(ctx context.Context) (*manifest, error) {
	data, err := s.request(ctx, http.MethodGet, "/manifest", nil)
	if err != nil {
		return nil, err
	}
	var found manifest
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, fmt.Errorf("the manifest is not valid: %w", err)
	}
	return &found, nil
}

func (s *server) callTool(ctx context.Context, name string, input json.RawMessage) (json.RawMessage, error) {
	return s.request(ctx, http.MethodPost, "/tools/"+url.PathEscape(name), input)
}

func (s *server) request(ctx context.Context, method, path string, input []byte) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	response, err := s.send(ctx, method, path, "application/json", input)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var answer struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
		Error   struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&answer); err != nil {
		return nil, &serverError{status: response.StatusCode, message: fmt.Sprintf("the server answered %d without data", response.StatusCode)}
	}
	if !answer.Success {
		message := answer.Error.Message
		if message == "" {
			message = fmt.Sprintf("the server answered %d", response.StatusCode)
		}
		return nil, &serverError{status: response.StatusCode, code: answer.Error.Code, message: message}
	}
	return answer.Data, nil
}

// listen calls onNotice for every "notice" of the live stream, and returns when
// the stream ends.
func (s *server) listen(ctx context.Context, onNotice func()) error {
	response, err := s.send(ctx, http.MethodGet, "/events", "text/event-stream", nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return &serverError{status: response.StatusCode, message: fmt.Sprintf("the server answered %d", response.StatusCode)}
	}
	event := ""
	lines := bufio.NewScanner(response.Body)
	for lines.Scan() {
		line := lines.Text()
		if name, found := strings.CutPrefix(line, "event:"); found {
			event = strings.TrimSpace(name)
		}
		// An empty line ends an event.
		if line == "" {
			if event == "notice" {
				onNotice()
			}
			event = ""
		}
	}
	return lines.Err()
}

func (s *server) send(ctx context.Context, method, path, accept string, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, s.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+s.token)
	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", "agent-bridge/"+version)
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	return s.client.Do(request)
}
