package domain

import (
	"encoding/json"
	"errors"
)

var (
	ErrInvalidChat = errors.New("conversa inválida")
	// ErrAssistantBusy o modelo local atende poucas requisições por vez
	ErrAssistantBusy = errors.New("o assistente está ocupado, tente novamente em instantes")
	// ErrAssistantUnavailable falha ao falar com o modelo (Ollama fora do ar etc.)
	ErrAssistantUnavailable = errors.New("assistente indisponível no momento")
)

const (
	MaxMessages       = 20
	MaxMessageLength  = 4000
	RoleUser          = "user"
	RoleAssistantChat = "assistant"
)

// ChatMessage mensagem do histórico enviada pelo front. Só aceita "user" e
// "assistant": instruções de sistema e resultados de ferramentas ficam no backend.
type ChatMessage struct {
	Role    string `json:"role" binding:"required" example:"user"`
	Content string `json:"content" binding:"required" example:"Quantos produtos estão com estoque baixo?"`
}

// ChatRequest a conversa é stateless: o front manda o histórico a cada pergunta
type ChatRequest struct {
	Messages []ChatMessage `json:"messages" binding:"required,min=1"`
}

// ToolUsage ferramenta que a IA chamou para responder (útil para o front
// mostrar "consultei: relatório X" e para auditoria)
type ToolUsage struct {
	Name      string          `json:"name" example:"produtos_estoque_baixo"`
	Arguments json.RawMessage `json:"arguments" swaggertype:"object"`
	Error     string          `json:"error,omitempty"`
}

type ChatResponse struct {
	Reply      string      `json:"reply"`
	ToolsUsed  []ToolUsage `json:"tools_used"`
	Model      string      `json:"model" example:"gpt-oss:20b"`
	DurationMs int64       `json:"duration_ms"`
}
