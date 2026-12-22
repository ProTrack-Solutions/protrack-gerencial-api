// Package client fala com a Graph API para criar templates e consultar o status deles.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/ProTrack-Solutions/protrack-api/internal/metagraph"
	"github.com/ProTrack-Solutions/protrack-api/internal/whatsapp_automations/domain"
)

type Client struct {
	graph *metagraph.Client
}

func NewClient(graph *metagraph.Client) *Client {
	return &Client{graph: graph}
}

// MetaTemplate é o que a Meta devolve sobre um template.
type MetaTemplate struct {
	ID              string
	Status          string // minúsculas: pending, approved, rejected, paused...
	Category        string // minúsculas: marketing, utility...
	RejectionReason string
}

// Component é um bloco do template na Graph API (HEADER, BODY, FOOTER).
type Component struct {
	Type    string         `json:"type"`
	Format  string         `json:"format,omitempty"`
	Text    string         `json:"text"`
	Example map[string]any `json:"example,omitempty"`
}

type createRequest struct {
	Name       string      `json:"name"`
	Language   string      `json:"language"`
	Category   string      `json:"category"`
	Components []Component `json:"components"`
}

// BuildComponents monta header/body/footer com os exemplos que a Meta exige
// para aprovar templates com variáveis.
func BuildComponents(req domain.CreatePlatformTemplateRequest) []Component {
	var comps []Component

	if req.HeaderText != nil {
		h := Component{Type: "HEADER", Format: "TEXT", Text: *req.HeaderText}
		if req.HeaderVariable != nil {
			h.Example = map[string]any{"header_text": []string{domain.Variable(*req.HeaderVariable).Example()}}
		}
		comps = append(comps, h)
	}

	body := Component{Type: "BODY", Text: req.BodyText}
	if len(req.Variables) > 0 {
		examples := make([]string, len(req.Variables))
		for i, v := range req.Variables {
			examples[i] = v.Example()
		}
		body.Example = map[string]any{"body_text": [][]string{examples}}
	}
	comps = append(comps, body)

	if req.FooterText != nil {
		comps = append(comps, Component{Type: "FOOTER", Text: *req.FooterText})
	}
	return comps
}

// CreateTemplate envia o template para aprovação no WABA informado.
func (c *Client) CreateTemplate(ctx context.Context, wabaID, accessToken string, req domain.CreatePlatformTemplateRequest) (MetaTemplate, error) {
	payload := createRequest{
		Name:       req.Name,
		Language:   req.LanguageCode,
		Category:   strings.ToUpper(req.Category),
		Components: BuildComponents(req),
	}

	raw, err := c.graph.Do(ctx, http.MethodPost, wabaID+"/message_templates", accessToken, payload)
	if err != nil {
		return MetaTemplate{}, err
	}

	var res struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Category string `json:"category"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return MetaTemplate{}, fmt.Errorf("resposta inesperada da Meta ao criar template: %w", err)
	}
	return MetaTemplate{
		ID:       res.ID,
		Status:   strings.ToLower(res.Status),
		Category: strings.ToLower(res.Category),
	}, nil
}

// GetTemplate busca o status atual de um template pelo id da Meta.
func (c *Client) GetTemplate(ctx context.Context, metaTemplateID, accessToken string) (MetaTemplate, error) {
	raw, err := c.graph.Do(ctx, http.MethodGet, metaTemplateID+"?fields=id,status,category,rejected_reason", accessToken, nil)
	if err != nil {
		return MetaTemplate{}, err
	}

	var res struct {
		ID             string `json:"id"`
		Status         string `json:"status"`
		Category       string `json:"category"`
		RejectedReason string `json:"rejected_reason"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return MetaTemplate{}, fmt.Errorf("resposta inesperada da Meta ao buscar template: %w", err)
	}

	reason := res.RejectedReason
	if strings.EqualFold(reason, "NONE") {
		reason = ""
	}
	return MetaTemplate{
		ID:              res.ID,
		Status:          strings.ToLower(res.Status),
		Category:        strings.ToLower(res.Category),
		RejectionReason: reason,
	}, nil
}
