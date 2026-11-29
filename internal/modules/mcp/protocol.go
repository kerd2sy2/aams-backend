package mcp

import (
	"context"
	"encoding/json"

	"delivery-backend/internal/domain"

	"github.com/google/uuid"
)

const (
	MCPProtocolVersion = "2025-03-26"
	MCPServerName      = "aams-mcp-server"
	MCPServerVersion   = "1.0.0"
)

// JSON-RPC 2.0 standard structures for MCP Streamable HTTP transport.
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}

type JSONRPCError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// Standard JSON-RPC error codes
const (
	ErrCodeParseError     = -32700
	ErrCodeInvalidRequest = -32600
	ErrCodeMethodNotFound = -32601
	ErrCodeInvalidParams  = -32602
	ErrCodeInternalError  = -32603
	ErrCodeForbidden      = -32003
)

type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   bool   `json:"openWorldHint"`
}

type ToolDefinition struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
	Annotations *ToolAnnotations       `json:"annotations,omitempty"`
}

type ToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type ToolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type ToolCallResult struct {
	Content []ToolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// AuthContext carries the verified AAMS admin identity and branch scope for an MCP call.
type AuthContext struct {
	Admin           *domain.Admin
	Role            string
	IsExecutive     bool
	EffectiveBranch *uuid.UUID
	ClientIP        string
}

type ToolHandlerFunc func(ctx context.Context, auth *AuthContext, rawArgs json.RawMessage) (interface{}, error)

// ToolSpec binds an MCP tool definition to its strict RBAC permission gate.
type ToolSpec struct {
	Definition          ToolDefinition
	ActionType          string   // "read" or "write"
	RequiredPermissions []string // Empty means any authenticated management user can invoke
	Handler             ToolHandlerFunc
}
