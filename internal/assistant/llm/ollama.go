// Package llm fala com o modelo de linguagem. Hoje só existe o Ollama
// (rodando local), mas o serviço depende apenas da interface Client, então dá
// para trocar de provedor sem mexer nas ferramentas.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Client conversa com o modelo: recebe o histórico + ferramentas e devolve a
// próxima mensagem do assistente (texto ou pedidos de ferramenta).
type Client interface {
	Chat(ctx context.Context, req ChatRequest) (Message, error)
	Model() string
}

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role      Role       `json:"role"`
	Content   string     `json:"content"`
	Thinking  string     `json:"thinking,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// ToolName identifica de qual ferramenta veio o resultado (role=tool)
	ToolName string `json:"tool_name,omitempty"`
}

type ToolCall struct {
	ID       string           `json:"id,omitempty"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// Tool definição de ferramenta no formato function calling (JSON Schema)
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type ChatRequest struct {
	Messages []Message
	Tools    []Tool
}

// OllamaConfig parâmetros do servidor Ollama
type OllamaConfig struct {
	BaseURL string // ex.: http://localhost:11434
	Model   string // ex.: gpt-oss:20b
	// Think nível de raciocínio do gpt-oss: low, medium ou high
	Think string
	// NumCtx tamanho da janela de contexto pedida ao Ollama
	NumCtx int
}

type Ollama struct {
	cfg  OllamaConfig
	http *http.Client
}

func NewOllama(cfg OllamaConfig) *Ollama {
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	// Sem timeout no client: quem controla é o context de cada requisição
	return &Ollama{cfg: cfg, http: &http.Client{}}
}

func (o *Ollama) Model() string { return o.cfg.Model }

type ollamaChatRequest struct {
	Model    string         `json:"model"`
	Messages []Message      `json:"messages"`
	Tools    []Tool         `json:"tools,omitempty"`
	Stream   bool           `json:"stream"`
	Think    any            `json:"think,omitempty"`
	Options  map[string]any `json:"options,omitempty"`
}

type ollamaChatResponse struct {
	Message Message `json:"message"`
	Done    bool    `json:"done"`
	Error   string  `json:"error,omitempty"`
}

func (o *Ollama) Chat(ctx context.Context, req ChatRequest) (Message, error) {
	body := ollamaChatRequest{
		Model:    o.cfg.Model,
		Messages: req.Messages,
		Tools:    req.Tools,
		Stream:   false,
		Options: map[string]any{
			// Respostas sobre números: quanto menos criatividade, melhor
			"temperature": 0.2,
		},
	}
	if o.cfg.Think != "" {
		body.Think = o.cfg.Think
	}
	if o.cfg.NumCtx > 0 {
		body.Options["num_ctx"] = o.cfg.NumCtx
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return Message{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.cfg.BaseURL+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return Message{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := o.http.Do(httpReq)
	if err != nil {
		return Message{}, fmt.Errorf("ollama: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Message{}, fmt.Errorf("ollama: lendo resposta: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Message{}, fmt.Errorf("ollama: status %d: %s", resp.StatusCode, truncate(string(raw), 500))
	}

	var out ollamaChatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return Message{}, fmt.Errorf("ollama: resposta inválida: %w", err)
	}
	if out.Error != "" {
		return Message{}, fmt.Errorf("ollama: %s", out.Error)
	}
	return out.Message, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
