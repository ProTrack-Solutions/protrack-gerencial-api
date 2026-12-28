// Package client fala com o serviço de push da Expo, que repassa as
// notificações para a Apple (APNs) e o Google (FCM).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/domain"
)

const (
	defaultBaseURL = "https://exp.host/--/api/v2/push"
	// Limites da Expo por requisição
	MaxMessages = 100
	MaxReceipts = 1000

	requestTimeout = 15 * time.Second
	maxAttempts    = 3
)

// ErrTemporary marca falhas que podem dar certo depois (rede, 429 e 5xx).
var ErrTemporary = errors.New("serviço de push indisponível")

type Client struct {
	http        *http.Client
	baseURL     string
	accessToken string
	retryDelay  time.Duration
}

// NewClient cria o cliente. accessToken só é necessário se a segurança
// reforçada de push estiver ligada no projeto da Expo.
func NewClient(accessToken string) *Client {
	return &Client{
		http:        &http.Client{Timeout: requestTimeout},
		baseURL:     defaultBaseURL,
		accessToken: accessToken,
		retryDelay:  time.Second,
	}
}

// Send envia até MaxMessages mensagens e devolve um ticket para cada uma.
func (c *Client) Send(ctx context.Context, messages []domain.Message) ([]domain.Ticket, error) {
	var tickets []domain.Ticket
	if err := c.post(ctx, "/send", messages, &tickets); err != nil {
		return nil, err
	}
	if len(tickets) != len(messages) {
		return nil, fmt.Errorf("a expo devolveu %d tickets para %d mensagens", len(tickets), len(messages))
	}
	return tickets, nil
}

// Receipts busca o resultado da entrega de até MaxReceipts tickets.
func (c *Client) Receipts(ctx context.Context, ids []string) (map[string]domain.Receipt, error) {
	receipts := map[string]domain.Receipt{}
	err := c.post(ctx, "/getReceipts", map[string][]string{"ids": ids}, &receipts)
	return receipts, err
}

func (c *Client) post(ctx context.Context, path string, payload, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	for attempt := 1; ; attempt++ {
		err = c.do(ctx, path, body, out)
		if err == nil || !errors.Is(err, ErrTemporary) || attempt == maxAttempts {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(c.retryDelay << (attempt - 1)):
		}
	}
}

func (c *Client) do(ctx context.Context, path string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.accessToken)
	}

	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTemporary, err)
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, 5<<20))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTemporary, err)
	}
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= http.StatusInternalServerError {
		return fmt.Errorf("%w: status %d", ErrTemporary, res.StatusCode)
	}

	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("resposta inválida da expo (status %d): %w", res.StatusCode, err)
	}
	if len(envelope.Errors) > 0 {
		return fmt.Errorf("expo recusou o envio: %s: %s", envelope.Errors[0].Code, envelope.Errors[0].Message)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("expo respondeu com status %d", res.StatusCode)
	}
	return json.Unmarshal(envelope.Data, out)
}
