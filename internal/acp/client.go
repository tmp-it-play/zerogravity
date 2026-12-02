package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Event is an asynchronous message emitted by the ACP server.
type Event interface {
	isACPEvent()
}

// UpdateEvent wraps a session/update notification from the server.
type UpdateEvent struct {
	Notification SessionUpdateNotification
}

func (UpdateEvent) isACPEvent() {}

// PermissionEvent wraps a server -> client session/request_permission call.
type PermissionEvent struct {
	Params RequestPermissionParams

	respondOnce sync.Once
	respondFn   func(RequestPermissionResult) error
}

func (*PermissionEvent) isACPEvent() {}

// RespondSelected replies to the server with the chosen optionId.
func (e *PermissionEvent) RespondSelected(optionID string) error {
	var err error
	e.respondOnce.Do(func() {
		err = e.respondFn(RequestPermissionResult{
			Outcome: PermissionOutcome{
				Outcome:  "selected",
				OptionID: optionID,
			},
		})
	})
	return err
}

// RespondCancelled replies to the server indicating the permission prompt was cancelled.
func (e *PermissionEvent) RespondCancelled() error {
	var err error
	e.respondOnce.Do(func() {
		err = e.respondFn(RequestPermissionResult{
			Outcome: PermissionOutcome{
				Outcome: "cancelled",
			},
		})
	})
	return err
}

// ClosedEvent is emitted once when the transport read loop terminates.
type ClosedEvent struct {
	Err    error
	Stderr string
}

func (ClosedEvent) isACPEvent() {}

type rpcResponse struct {
	result json.RawMessage
	err    error
}

// Client manages JSON-RPC 2.0 communication with an ACP server over stdio.
type Client struct {
	reader  io.Reader
	writer  io.WriteCloser
	process *ProcessTransport

	writeMu sync.Mutex

	nextID atomic.Int64

	pendingMu sync.Mutex
	pending   map[string]chan rpcResponse

	events chan Event

	closeOnce sync.Once
	closedCh  chan struct{}
	readDone  chan struct{}
}

// Start spawns an `agy acp` subprocess and returns a connected Client.
func Start(cfg ProcessConfig) (*Client, error) {
	pt, err := StartProcess(cfg)
	if err != nil {
		return nil, err
	}
	c := newClient(pt.Reader(), pt.Writer(), pt)
	return c, nil
}

// NewClientFromStreams creates a Client backed by arbitrary streams (useful for tests).
func NewClientFromStreams(r io.Reader, w io.WriteCloser) *Client {
	return newClient(r, w, nil)
}

func newClient(r io.Reader, w io.WriteCloser, pt *ProcessTransport) *Client {
	c := &Client{
		reader:   r,
		writer:   w,
		process:  pt,
		pending:  make(map[string]chan rpcResponse),
		events:   make(chan Event, 256),
		closedCh: make(chan struct{}),
		readDone: make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Events returns a read-only channel of server notifications, permission requests, and closure.
func (c *Client) Events() <-chan Event {
	return c.events
}

// Close shuts down the client, cancels pending RPC calls, and terminates the subprocess.
func (c *Client) Close() error {
	var closeErr error
	c.closeOnce.Do(func() {
		close(c.closedCh)
		if c.process != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			closeErr = c.process.Close(ctx)
		} else if c.writer != nil {
			closeErr = c.writer.Close()
		}
		c.failAllPending(errors.New("acp client closed"))
	})
	return closeErr
}

// Initialize performs the ACP initialize handshake.
func (c *Client) Initialize(ctx context.Context, clientName, clientVersion string) (*InitializeResult, error) {
	if clientName == "" {
		clientName = "zerogravity"
	}
	if clientVersion == "" {
		clientVersion = "0.1.0"
	}
	var res InitializeResult
	err := c.call(ctx, "initialize", InitializeParams{
		ProtocolVersion:    ProtocolVersion,
		ClientInfo:         ClientInfo{Name: clientName, Version: clientVersion},
		ClientCapabilities: map[string]any{},
	}, &res)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// NewSession starts a new ACP session in the specified working directory.
func (c *Client) NewSession(ctx context.Context, cwd string) (*NewSessionResult, error) {
	return c.NewSessionWithOptions(ctx, NewSessionOptions{Cwd: cwd})
}

// NewSessionWithOptions creates a session, optionally appending to agy's system prompt.
func (c *Client) NewSessionWithOptions(ctx context.Context, opts NewSessionOptions) (*NewSessionResult, error) {
	params := NewSessionParams{Cwd: opts.Cwd, MCPServers: []any{}}
	if opts.SystemPromptAppend != "" {
		params.Meta = &NewSessionMeta{Antigravity: AntigravityMeta{
			SystemPrompt: &SystemPromptMeta{Append: opts.SystemPromptAppend},
		}}
	}
	var res NewSessionResult
	if err := c.call(ctx, "session/new", params, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ListSessions returns sessions known to agy. The server may include other
// workspaces; callers filter with NormalizeACPCwd.
func (c *Client) ListSessions(ctx context.Context, cwd string) ([]SessionSummary, error) {
	var res ListSessionsResult
	if err := c.call(ctx, "session/list", ListSessionsParams{Cwd: cwd}, &res); err != nil {
		return nil, err
	}
	return res.Sessions, nil
}

// ResumeSession reattaches to an existing session and returns its current state.
func (c *Client) ResumeSession(ctx context.Context, sessionID, cwd string) (*NewSessionResult, error) {
	var res NewSessionResult
	err := c.call(ctx, "session/resume", ResumeSessionParams{SessionID: sessionID, Cwd: cwd, MCPServers: []any{}}, &res)
	if err != nil {
		return nil, err
	}
	if res.SessionID == "" {
		res.SessionID = sessionID
	}
	return &res, nil
}

// CloseSession closes an existing ACP session if supported by the server.
func (c *Client) CloseSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return c.call(ctx, "session/close", CloseSessionParams{SessionID: sessionID}, nil)
}

// SetMode changes the session permission/execution mode (e.g. default, accept-edits, auto, plan).
func (c *Client) SetMode(ctx context.Context, sessionID, modeID string) error {
	return c.call(ctx, "session/set_mode", SetModeParams{
		SessionID: sessionID,
		ModeID:    modeID,
	}, nil)
}

// SetModel changes the active model by full modelId (e.g. gemini-4-neon-high).
func (c *Client) SetModel(ctx context.Context, sessionID, modelID string) error {
	return c.call(ctx, "session/set_model", SetModelParams{
		SessionID: sessionID,
		ModelID:   modelID,
	}, nil)
}

// SetConfigOption updates a session config option (e.g. model, thought_level, mode).
func (c *Client) SetConfigOption(ctx context.Context, sessionID, configID, value string) (*SetConfigOptionResult, error) {
	var res SetConfigOptionResult
	err := c.call(ctx, "session/set_config_option", SetConfigOptionParams{
		SessionID: sessionID,
		ConfigID:  configID,
		Value:     value,
	}, &res)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// Prompt sends a user text prompt and blocks until the turn finishes or is cancelled.
func (c *Client) Prompt(ctx context.Context, sessionID, text string) (*PromptResult, error) {
	var res PromptResult
	err := c.call(ctx, "session/prompt", PromptParams{
		SessionID: sessionID,
		Prompt: []PromptBlock{
			{Type: "text", Text: text},
		},
	}, &res)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// Cancel sends a session/cancel notification to abort the currently running prompt.
func (c *Client) Cancel(sessionID string) error {
	return c.notify("session/cancel", CancelParams{SessionID: sessionID})
}

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	select {
	case <-c.closedCh:
		return errors.New("acp client closed")
	default:
	}

	idNum := c.nextID.Add(1)
	idKey := strconv.FormatInt(idNum, 10)
	idRaw := json.RawMessage(idKey)

	var paramsRaw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("marshal %s params: %w", method, err)
		}
		paramsRaw = b
	}

	ch := make(chan rpcResponse, 1)
	c.pendingMu.Lock()
	c.pending[idKey] = ch
	c.pendingMu.Unlock()

	msg := RPCMessage{
		JSONRPC: JSONRPCVersion,
		ID:      idRaw,
		Method:  method,
		Params:  paramsRaw,
	}
	if err := c.writeMessage(msg); err != nil {
		c.pendingMu.Lock()
		delete(c.pending, idKey)
		c.pendingMu.Unlock()
		return err
	}

	select {
	case resp := <-ch:
		if resp.err != nil {
			return resp.err
		}
		if out != nil && len(resp.result) > 0 && string(resp.result) != "null" {
			if err := json.Unmarshal(resp.result, out); err != nil {
				return fmt.Errorf("unmarshal %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, idKey)
		c.pendingMu.Unlock()
		return ctx.Err()
	case <-c.closedCh:
		c.pendingMu.Lock()
		delete(c.pending, idKey)
		c.pendingMu.Unlock()
		return errors.New("acp client closed")
	}
}

func (c *Client) notify(method string, params any) error {
	var paramsRaw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("marshal %s notification: %w", method, err)
		}
		paramsRaw = b
	}
	return c.writeMessage(RPCMessage{
		JSONRPC: JSONRPCVersion,
		Method:  method,
		Params:  paramsRaw,
	})
}

func (c *Client) writeResult(id json.RawMessage, result any) error {
	resRaw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return c.writeMessage(RPCMessage{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Result:  resRaw,
	})
}

func (c *Client) writeError(id json.RawMessage, code int, message string) error {
	return c.writeMessage(RPCMessage{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error: &RPCError{
			Code:    code,
			Message: message,
		},
	})
}

func (c *Client) writeMessage(msg RPCMessage) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	b = append(b, '\n')

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if c.writer == nil {
		return errors.New("acp writer not initialized")
	}
	_, err = c.writer.Write(b)
	return err
}

func (c *Client) readLoop() {
	defer close(c.readDone)

	br := bufio.NewReaderSize(c.reader, 256*1024)
	var readErr error

	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			c.handleLine(trimmed)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
	}

	stderrTail := ""
	if c.process != nil {
		stderrTail = c.process.StderrTail()
	}

	failErr := readErr
	if failErr == nil {
		failErr = io.EOF
	}
	c.failAllPending(failErr)

	// Emit ClosedEvent unless client was explicitly closed first.
	select {
	case <-c.closedCh:
	default:
		c.emit(ClosedEvent{Err: readErr, Stderr: stderrTail})
	}
}

func (c *Client) handleLine(line []byte) {
	var msg RPCMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		return
	}

	hasID := len(msg.ID) > 0 && string(msg.ID) != "null"
	hasMethod := msg.Method != ""

	switch {
	case hasMethod && hasID:
		// Server -> Client JSON-RPC request (e.g., session/request_permission).
		c.handleServerRequest(msg)
	case hasMethod && !hasID:
		// Server -> Client notification (e.g., session/update).
		c.handleNotification(msg)
	case !hasMethod && hasID:
		// Response to a Client -> Server request.
		c.handleResponse(msg)
	}
}

func (c *Client) handleResponse(msg RPCMessage) {
	key := normalizeID(msg.ID)
	c.pendingMu.Lock()
	ch, ok := c.pending[key]
	if ok {
		delete(c.pending, key)
	}
	c.pendingMu.Unlock()

	if !ok {
		return
	}
	if msg.Error != nil {
		ch <- rpcResponse{err: msg.Error}
		return
	}
	ch <- rpcResponse{result: msg.Result}
}

func (c *Client) handleNotification(msg RPCMessage) {
	if msg.Method != "session/update" {
		return
	}
	var notif SessionUpdateNotification
	if err := json.Unmarshal(msg.Params, &notif); err != nil {
		return
	}
	c.emit(UpdateEvent{Notification: notif})
}

func (c *Client) handleServerRequest(msg RPCMessage) {
	idCopy := append(json.RawMessage(nil), msg.ID...)
	if msg.Method != "session/request_permission" {
		_ = c.writeError(idCopy, -32601, fmt.Sprintf("method not supported by client: %s", msg.Method))
		return
	}

	var params RequestPermissionParams
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		_ = c.writeError(idCopy, -32602, fmt.Sprintf("invalid request_permission params: %v", err))
		return
	}

	ev := &PermissionEvent{
		Params: params,
		respondFn: func(res RequestPermissionResult) error {
			return c.writeResult(idCopy, res)
		},
	}
	c.emit(ev)
}

func (c *Client) emit(ev Event) {
	select {
	case c.events <- ev:
	case <-c.closedCh:
	}
}

func (c *Client) failAllPending(err error) {
	c.pendingMu.Lock()
	pending := c.pending
	c.pending = make(map[string]chan rpcResponse)
	c.pendingMu.Unlock()

	for _, ch := range pending {
		select {
		case ch <- rpcResponse{err: err}:
		default:
		}
	}
}

func normalizeID(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	return string(trimmed)
}
