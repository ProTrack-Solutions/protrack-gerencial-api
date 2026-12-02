//go:build ollama

// Mede o efeito do prompt fixo no cache do Ollama (roda sob demanda):
//
//	OLLAMA_URL=http://localhost:11434 go test -tags ollama -v -run PromptCache ./internal/assistant/service/
package service

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/llm"
)

func TestOllama_PromptCache(t *testing.T) {
	url := os.Getenv("OLLAMA_URL")
	if url == "" {
		url = "http://localhost:11434"
	}
	client := llm.NewOllama(llm.OllamaConfig{BaseURL: url, Model: "gpt-oss:20b", Think: "low", NumCtx: 16384, KeepAlive: "24h"})
	tools := NewService(client, Deps{}, Config{}).toolDefs

	// Perguntas de empresas e horários diferentes, como chegam em produção
	asks := []struct {
		company string
		at      time.Time
		q       string
	}{
		{"Loja A", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), "Como está meu negócio hoje?"},
		{"Mercado B", time.Date(2026, 12, 1, 9, 1, 0, 0, time.UTC), "Quem está me devendo?"},
		{"Loja A", time.Date(2026, 12, 1, 9, 2, 0, 0, time.UTC), "O que preciso repor?"},
		{"Ótica C", time.Date(2026, 12, 1, 9, 3, 0, 0, time.UTC), "Qual a projeção do mês?"},
	}

	// Layout antigo: empresa e hora no topo do prompt de sistema
	oldLayout := func(company string, at time.Time, q string) []llm.Message {
		header := fmt.Sprintf("Empresa %q. Hoje é %s, %s.\n\n", company, weekdayNames[at.Weekday()], at.Format("02/01/2006 15:04"))
		return []llm.Message{{Role: llm.RoleSystem, Content: header + systemPrompt}, {Role: llm.RoleUser, Content: q}}
	}
	newLayout := func(company string, at time.Time, q string) []llm.Message {
		return buildMessages([]domain.ChatMessage{{Role: "user", Content: q}}, company, at)
	}

	for _, layout := range []struct {
		name  string
		build func(string, time.Time, string) []llm.Message
	}{{"antigo", oldLayout}, {"novo", newLayout}} {
		var total time.Duration
		for i, a := range asks {
			r, err := client.Chat(context.Background(), llm.ChatRequest{Messages: layout.build(a.company, a.at, a.q), Tools: tools, MaxTokens: 1})
			if err != nil {
				t.Fatal(err)
			}
			s := r.Stats
			if i > 0 { // a primeira só prepara o cache para a comparação ser justa
				total += s.PromptEval
			}
			t.Logf("[%s] %-9s prompt=%d tokens, cache=%d, leitura=%s", layout.name, a.company, s.PromptTokens, s.CachedTokens, s.PromptEval.Round(time.Millisecond))
		}
		t.Logf("[%s] leitura do prompt somada (perguntas 2 a 4): %s", layout.name, total.Round(time.Millisecond))
	}
}
