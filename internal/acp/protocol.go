package acp

import "encoding/json"

const (
	JSONRPCVersion  = "2.0"
	ProtocolVersion = 1
)

// RPCMessage is a generic JSON-RPC 2.0 envelope covering requests, responses,
// and notifications in both directions.
type RPCMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError represents a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// --- initialize ---

type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type InitializeParams struct {
	ProtocolVersion    int            `json:"protocolVersion"`
	ClientInfo         ClientInfo     `json:"clientInfo"`
	ClientCapabilities map[string]any `json:"clientCapabilities,omitempty"`
}

type AgentInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type AuthMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type InitializeResult struct {
	ProtocolVersion   int             `json:"protocolVersion"`
	AgentInfo         AgentInfo       `json:"agentInfo"`
	AgentCapabilities json.RawMessage `json:"agentCapabilities,omitempty"`
	AuthMethods       []AuthMethod    `json:"authMethods,omitempty"`
}

// --- session/new ---

type NewSessionParams struct {
	Cwd        string          `json:"cwd"`
	MCPServers []any           `json:"mcpServers"`
	Meta       *NewSessionMeta `json:"_meta,omitempty"`
}

// NewSessionMeta carries agy-specific session options under "_meta".
type NewSessionMeta struct {
	Antigravity AntigravityMeta `json:"antigravity"`
}

type AntigravityMeta struct {
	SystemPrompt *SystemPromptMeta `json:"systemPrompt,omitempty"`
}

type SystemPromptMeta struct {
	Append string `json:"append,omitempty"`
}

// NewSessionOptions configures session/new.
type NewSessionOptions struct {
	Cwd string
	// SystemPromptAppend is sent once at session start as a fixed prefix so it stays
	// prompt-cache friendly; empty sends no _meta at all.
	SystemPromptAppend string
}

// --- session/list, session/resume ---

type ListSessionsParams struct {
	Cwd string `json:"cwd,omitempty"`
}

type SessionSummary struct {
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Title     string `json:"title,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type ListSessionsResult struct {
	Sessions []SessionSummary `json:"sessions"`
}

type ResumeSessionParams struct {
	SessionID  string `json:"sessionId"`
	Cwd        string `json:"cwd"`
	MCPServers []any  `json:"mcpServers"`
}

type ModelInfo struct {
	ModelID string `json:"modelId"`
	Name    string `json:"name"`
}

type ModelsState struct {
	CurrentModelID  string      `json:"currentModelId"`
	AvailableModels []ModelInfo `json:"availableModels"`
}

type ModeInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type ModesState struct {
	CurrentModeID  string     `json:"currentModeId"`
	AvailableModes []ModeInfo `json:"availableModes"`
}

type ConfigOptionValue struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type ConfigOption struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Category     string              `json:"category,omitempty"`
	Type         string              `json:"type,omitempty"`
	CurrentValue string              `json:"currentValue"`
	Options      []ConfigOptionValue `json:"options,omitempty"`
}

type NewSessionResult struct {
	SessionID     string          `json:"sessionId"`
	Models        *ModelsState    `json:"models,omitempty"`
	Modes         *ModesState     `json:"modes,omitempty"`
	ConfigOptions []ConfigOption  `json:"configOptions,omitempty"`
	Meta          json.RawMessage `json:"_meta,omitempty"`
}

// --- session/close ---

type CloseSessionParams struct {
	SessionID string `json:"sessionId"`
}

// --- session/set_mode, session/set_model, session/set_config_option ---

type SetModeParams struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

type SetModelParams struct {
	SessionID string `json:"sessionId"`
	ModelID   string `json:"modelId"`
}

type SetConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Value     string `json:"value"`
}

type SetConfigOptionResult struct {
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
}

// --- session/prompt & session/cancel ---

type PromptBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

type PromptParams struct {
	SessionID string        `json:"sessionId"`
	Prompt    []PromptBlock `json:"prompt"`
}

type PromptUsage struct {
	InputTokens       int `json:"inputTokens"`
	OutputTokens      int `json:"outputTokens"`
	CachedReadTokens  int `json:"cachedReadTokens"`
	CachedWriteTokens int `json:"cachedWriteTokens"`
	ThoughtTokens     int `json:"thoughtTokens"`
	TotalTokens       int `json:"totalTokens"`
}

type PromptResult struct {
	StopReason string       `json:"stopReason"`
	Usage      *PromptUsage `json:"usage,omitempty"`
}

type CancelParams struct {
	SessionID string `json:"sessionId"`
}

// --- session/update notification ---

type SessionUpdateNotification struct {
	SessionID string        `json:"sessionId"`
	Update    SessionUpdate `json:"update"`
}

type ContentBlock struct {
	Type    string        `json:"type"`
	Text    string        `json:"text,omitempty"`
	Path    string        `json:"path,omitempty"`
	OldText string        `json:"oldText,omitempty"`
	NewText string        `json:"newText,omitempty"`
	Content *ContentBlock `json:"content,omitempty"`
}

type ToolLocation struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

type AvailableCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// SessionUpdate represents the union payload inside session/update notifications.
type SessionUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`

	// agent_message_chunk, agent_thought_chunk
	Content *ContentBlock `json:"content,omitempty"`

	// tool_call, tool_call_update
	ToolCallID  string          `json:"toolCallId,omitempty"`
	Name        string          `json:"name,omitempty"`
	Status      string          `json:"status,omitempty"`
	Kind        string          `json:"kind,omitempty"`
	Title       string          `json:"title,omitempty"`
	Args        json.RawMessage `json:"args,omitempty"`
	RawInput    json.RawMessage `json:"rawInput,omitempty"`
	RawOutput   json.RawMessage `json:"rawOutput,omitempty"`
	Locations   []ToolLocation  `json:"locations,omitempty"`
	ToolContent []ContentBlock  `json:"-"`

	// usage_update
	Used int `json:"used,omitempty"`
	Size int `json:"size,omitempty"`

	// current_mode_update
	CurrentModeID string `json:"currentModeId,omitempty"`

	// config_option_update
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`

	// available_commands_update
	AvailableCommands []AvailableCommand `json:"availableCommands,omitempty"`
}

// UnmarshalJSON handles the polymorphic "content" field which is an object on
// agent_*_chunk updates and an array on tool_call_update updates.
func (u *SessionUpdate) UnmarshalJSON(data []byte) error {
	type alias SessionUpdate
	var raw struct {
		alias
		RawContent json.RawMessage `json:"content,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*u = SessionUpdate(raw.alias)
	u.Content = nil
	u.ToolContent = nil

	if len(raw.RawContent) > 0 && string(raw.RawContent) != "null" {
		trimmed := trimSpaceBytes(raw.RawContent)
		if len(trimmed) > 0 {
			switch trimmed[0] {
			case '{':
				var block ContentBlock
				if err := json.Unmarshal(trimmed, &block); err == nil {
					u.Content = &block
				}
			case '[':
				var blocks []ContentBlock
				if err := json.Unmarshal(trimmed, &blocks); err == nil {
					u.ToolContent = blocks
				}
			}
		}
	}
	return nil
}

func trimSpaceBytes(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}

// --- session/request_permission (server -> client request) ---

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind,omitempty"` // allow_once, allow_always, reject_once, reject_always
}

type PermissionToolCall struct {
	ToolCallID string          `json:"toolCallId,omitempty"`
	Title      string          `json:"title,omitempty"`
	Name       string          `json:"name,omitempty"`
	Kind       string          `json:"kind,omitempty"`
	Status     string          `json:"status,omitempty"`
	RawInput   json.RawMessage `json:"rawInput,omitempty"`
	Locations  []ToolLocation  `json:"locations,omitempty"`
	Content    []ContentBlock  `json:"content,omitempty"`
}

type RequestPermissionParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  PermissionToolCall `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

type PermissionOutcome struct {
	Outcome  string `json:"outcome"`            // "selected" | "cancelled"
	OptionID string `json:"optionId,omitempty"` // present when outcome == "selected"
}

type RequestPermissionResult struct {
	Outcome PermissionOutcome `json:"outcome"`
}
