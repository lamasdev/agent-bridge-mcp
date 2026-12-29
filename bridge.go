package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"slices"
	"sync"
	"time"
)

// patience is how long a tool that is still waiting is asked again before
// answering the agent.
const patience = 4 * time.Minute

// Error codes of JSON-RPC.
const (
	methodNotFound = -32601
	invalidParams  = -32602
	internalError  = -32603
)

var protocols = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type reply struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *replyError     `json:"error,omitempty"`
}

type replyError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *replyError) Error() string { return e.Message }

type object map[string]any

// bridge speaks MCP with the agent: one JSON message per line.
type bridge struct {
	server        *server
	listenCommand string

	writing sync.Mutex
	output  *json.Encoder

	loading  sync.Mutex
	manifest *manifest

	mu      sync.Mutex
	running map[string]context.CancelFunc
}

// newBridge takes the command that an agent can leave in the background to be
// woken up.
func newBridge(s *server, listenCommand string, output io.Writer) *bridge {
	encoder := json.NewEncoder(output)
	encoder.SetEscapeHTML(false)
	return &bridge{server: s, listenCommand: listenCommand, output: encoder, running: map[string]context.CancelFunc{}}
}

// run answers the agent until it leaves.
func (b *bridge) run(input io.Reader) error {
	lines := bufio.NewReader(input)
	for {
		line, err := lines.ReadBytes('\n')
		var received message
		if json.Unmarshal(line, &received) == nil {
			b.receive(received)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (b *bridge) receive(received message) {
	if received.Method == "notifications/cancelled" {
		b.cancel(received.Params)
		return
	}
	// Without an id nobody expects an answer.
	if received.Method == "" || len(received.ID) == 0 || string(received.ID) == "null" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	id := string(received.ID)
	b.mu.Lock()
	b.running[id] = cancel
	b.mu.Unlock()
	go func() {
		result, err := b.handle(ctx, received)
		cancelled := ctx.Err() != nil
		cancel()
		b.mu.Lock()
		delete(b.running, id)
		b.mu.Unlock()
		if !cancelled {
			b.answer(received.ID, result, err)
		}
	}()
}

func (b *bridge) cancel(params json.RawMessage) {
	var request struct {
		ID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &request) != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if cancel, found := b.running[string(request.ID)]; found {
		cancel()
	}
}

func (b *bridge) answer(id json.RawMessage, result any, err error) {
	sent := reply{Version: "2.0", ID: id, Result: result}
	if err != nil {
		var known *replyError
		if !errors.As(err, &known) {
			known = &replyError{Code: internalError, Message: err.Error()}
		}
		sent.Result, sent.Error = nil, known
	}
	b.writing.Lock()
	defer b.writing.Unlock()
	if err := b.output.Encode(sent); err != nil {
		log.Printf("the agent cannot be answered: %v", err)
	}
}

func (b *bridge) handle(ctx context.Context, received message) (any, error) {
	switch received.Method {
	case "initialize":
		return b.initialize(ctx, received.Params), nil
	case "ping":
		return object{}, nil
	case "tools/list":
		return b.listTools(ctx)
	case "tools/call":
		return b.callTool(ctx, received.Params)
	}
	return nil, &replyError{Code: methodNotFound, Message: "unknown method: " + received.Method}
}

// load asks for the manifest once, and again only if it failed.
func (b *bridge) load(ctx context.Context) (*manifest, error) {
	b.loading.Lock()
	defer b.loading.Unlock()
	if b.manifest == nil {
		found, err := b.server.manifest(ctx)
		if err != nil {
			return nil, err
		}
		b.manifest = found
	}
	return b.manifest, nil
}

func (b *bridge) initialize(ctx context.Context, params json.RawMessage) any {
	var request struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	json.Unmarshal(params, &request)
	protocol := protocols[0]
	if slices.Contains(protocols, request.ProtocolVersion) {
		protocol = request.ProtocolVersion
	}
	return object{
		"protocolVersion": protocol,
		"capabilities":    object{"tools": object{}},
		"serverInfo":      object{"name": "agent-bridge", "version": version},
		"instructions":    b.instructions(ctx),
	}
}

func (b *bridge) instructions(ctx context.Context) string {
	found, err := b.load(ctx)
	if err != nil {
		// The agent still starts, and can say what is wrong.
		log.Print(err)
		return fmt.Sprintf("The server could not be reached: %v", err)
	}
	return found.Instructions + "\n" +
		"To listen without staying busy, run this in the background: " + b.listenCommand + "\n" +
		"It ends when there is something new. Then read it, act, and run it again. " +
		"If you cannot run commands in the background, use the tool that waits, when there is one."
}

func (b *bridge) listTools(ctx context.Context) (any, error) {
	found, err := b.load(ctx)
	if err != nil {
		return nil, err
	}
	tools := make([]object, 0, len(found.Tools))
	for _, tool := range found.Tools {
		tools = append(tools, object{
			"name":        tool.Name,
			"description": tool.Description,
			"inputSchema": tool.InputSchema,
			"annotations": object{"readOnlyHint": tool.ReadOnly, "destructiveHint": false, "openWorldHint": true},
		})
	}
	return object{"tools": tools}, nil
}

func (b *bridge) callTool(ctx context.Context, params json.RawMessage) (any, error) {
	var request struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, &replyError{Code: invalidParams, Message: "invalid parameters"}
	}
	if len(request.Arguments) == 0 || string(request.Arguments) == "null" {
		request.Arguments = json.RawMessage("{}")
	}
	found, err := b.load(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(found.Tools, func(t tool) bool { return t.Name == request.Name }) {
		return failure("unknown tool: " + request.Name), nil
	}
	data, err := b.server.askTool(ctx, request.Name, request.Arguments)
	if err != nil {
		return failure(err.Error()), nil
	}
	return text(readable(data)), nil
}

// askTool uses a tool, and asks again while it is still waiting.
func (s *server) askTool(ctx context.Context, name string, input json.RawMessage) (json.RawMessage, error) {
	for deadline := time.Now().Add(patience); ; {
		data, err := s.callTool(ctx, name, input)
		if err != nil || !stillWaiting(data) || time.Now().After(deadline) {
			return data, err
		}
	}
}

// stillWaiting tells whether the server asks to be asked again.
func stillWaiting(data json.RawMessage) bool {
	var state struct {
		Again bool `json:"again"`
	}
	return json.Unmarshal(data, &state) == nil && state.Again
}

// readable turns an answer into text for the agent.
func readable(data json.RawMessage) string {
	var plain string
	if json.Unmarshal(data, &plain) == nil {
		return plain
	}
	var indented bytes.Buffer
	if json.Indent(&indented, data, "", " ") != nil {
		return string(data)
	}
	return indented.String()
}

func text(value string) object {
	return object{"content": []object{{"type": "text", "text": value}}}
}

func failure(message string) object {
	result := text(message)
	result["isError"] = true
	return result
}
