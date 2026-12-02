// Package llm fala com o modelo de linguagem. Hoje só existe o Ollama
// (rodando local), mas o serviço depende apenas da interface Client, então dá
// para trocar de provedor sem mexer nas ferramentas.
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client conversa com o modelo: recebe o histórico + ferramentas e devolve a
// próxima mensagem do assistente (texto ou pedidos de ferramenta).
type Client interface {
	Chat(ctx context.Context, req ChatRequest) (ChatResult, error)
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
	// OnContent, se definido, liga o streaming: recebe cada pedaço do texto
	// da resposta assim que o modelo gera
	OnContent func(delta string)
	// MaxTokens limita a geração (0 = sem limite). Usado no aquecimento.
	MaxTokens int
}

// Stats números de uma chamada, para medir onde o tempo vai
type Stats struct {
	PromptTokens int           // tokens do prompt (inclui os reaproveitados)
	CachedTokens int           // tokens do prompt que vieram do cache
	PromptEval   time.Duration // tempo lendo a parte nova do prompt
	OutputTokens int
	Generation   time.Duration
	Load         time.Duration // tempo carregando o modelo (cold start)
	Total        time.Duration
}

type ChatResult struct {
	Message Message
	Stats   Stats
}

// OllamaConfig parâmetros do servidor Ollama
type OllamaConfig struct {
	BaseURL string // ex.: http://localhost:11434
	Model   string // ex.: gpt-oss:20b
	// Think nível de raciocínio do gpt-oss: low, medium ou high
	Think string
	// NumCtx tamanho da janela de contexto pedida ao Ollama. Precisa ser o
	// mesmo em todas as chamadas: mudar faz o Ollama recarregar o modelo.
	NumCtx int
	// KeepAlive quanto tempo o modelo fica na memória sem uso (ex.: "24h",
	// "-1" = para sempre). Vazio usa o padrão do Ollama (5 min).
	KeepAlive string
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
	Model     string         `json:"model"`
	Messages  []Message      `json:"messages"`
	Tools     []Tool         `json:"tools,omitempty"`
	Stream    bool           `json:"stream"`
	Think     any            `json:"think,omitempty"`
	KeepAlive string         `json:"keep_alive,omitempty"`
	Options   map[string]any `json:"options,omitempty"`
}

type ollamaChatResponse struct {
	Message Message `json:"message"`
	Done    bool    `json:"done"`
	Error   string  `json:"error,omitempty"`

	PromptEvalCount       int   `json:"prompt_eval_count"`
	PromptEvalCachedCount int   `json:"prompt_eval_cached_count"`
	PromptEvalDuration    int64 `json:"prompt_eval_duration"`
	EvalCount             int   `json:"eval_count"`
	EvalDuration          int64 `json:"eval_duration"`
	LoadDuration          int64 `json:"load_duration"`
	TotalDuration         int64 `json:"total_duration"`
}

func (r ollamaChatResponse) stats() Stats {
	return Stats{
		PromptTokens: r.PromptEvalCount, // o Ollama já inclui os do cache aqui
		CachedTokens: r.PromptEvalCachedCount,
		PromptEval:   time.Duration(r.PromptEvalDuration),
		OutputTokens: r.EvalCount,
		Generation:   time.Duration(r.EvalDuration),
		Load:         time.Duration(r.LoadDuration),
		Total:        time.Duration(r.TotalDuration),
	}
}

func (o *Ollama) Chat(ctx context.Context, req ChatRequest) (ChatResult, error) {
	body := ollamaChatRequest{
		Model:     o.cfg.Model,
		Messages:  req.Messages,
		Tools:     req.Tools,
		Stream:    req.OnContent != nil,
		KeepAlive: o.cfg.KeepAlive,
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
	if req.MaxTokens > 0 {
		body.Options["num_predict"] = req.MaxTokens
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return ChatResult{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.cfg.BaseURL+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return ChatResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := o.http.Do(httpReq)
	if err != nil {
		return ChatResult{}, fmt.Errorf("ollama: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return ChatResult{}, fmt.Errorf("ollama: status %d: %s", resp.StatusCode, truncate(string(raw), 500))
	}

	if body.Stream {
		return readStream(resp.Body, req.OnContent)
	}

	var out ollamaChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return ChatResult{}, fmt.Errorf("ollama: resposta inválida: %w", err)
	}
	if out.Error != "" {
		return ChatResult{}, fmt.Errorf("ollama: %s", out.Error)
	}
	return ChatResult{Message: out.Message, Stats: out.stats()}, nil
}

// readStream lê o NDJSON do Ollama: cada linha traz um pedaço da mensagem;
// a última (done=true) traz as estatísticas. Pedidos de ferramenta podem vir
// em qualquer pedaço e são acumulados.
func readStream(r io.Reader, onContent func(string)) (ChatResult, error) {
	var msg Message
	var content, thinking strings.Builder
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var chunk ollamaChatResponse
		if err := json.Unmarshal(line, &chunk); err != nil {
			return ChatResult{}, fmt.Errorf("ollama: pedaço inválido no streaming: %w", err)
		}
		if chunk.Error != "" {
			return ChatResult{}, fmt.Errorf("ollama: %s", chunk.Error)
		}
		if msg.Role == "" {
			msg.Role = chunk.Message.Role
		}
		if d := chunk.Message.Content; d != "" {
			content.WriteString(d)
			onContent(d)
		}
		thinking.WriteString(chunk.Message.Thinking)
		msg.ToolCalls = append(msg.ToolCalls, chunk.Message.ToolCalls...)
		if chunk.Done {
			msg.Content = content.String()
			msg.Thinking = thinking.String()
			return ChatResult{Message: msg, Stats: chunk.stats()}, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return ChatResult{}, fmt.Errorf("ollama: lendo streaming: %w", err)
	}
	return ChatResult{}, fmt.Errorf("ollama: streaming terminou sem a mensagem final")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
