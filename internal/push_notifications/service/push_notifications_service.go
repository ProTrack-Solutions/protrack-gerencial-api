package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/client"
	"github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/rs/zerolog/log"
)

const (
	// Canal do Android criado pelo app (src/utils/push-notifications.ts)
	announcementsChannel = "avisos"
	// A mensagem inteira não pode passar de 4 KB; o texto completo fica no app
	maxBodyRunes = 300
	// Celular desligado por mais tempo que isso não recebe o aviso atrasado
	messageTTL = 24 * time.Hour
	// Tempo que a Expo pede antes de consultar o resultado das entregas
	receiptDelay = 15 * time.Minute
	// Prazo para devolver avisos à fila mesmo com o contexto do job vencido
	releaseTimeout = 10 * time.Second
)

var (
	ErrInvalidToken = errors.New("token de notificação inválido")
	ErrAppOnly      = errors.New("notificações só podem ser ativadas pelo aplicativo")
)

type Repository interface {
	SaveToken(ctx context.Context, arg db.UpsertPushTokenParams) error
	DeleteTokens(ctx context.Context, tokens []string) error
	ListTokensByCompanies(ctx context.Context, companyIDs []pgtype.UUID) ([]db.ListPushTokensByCompaniesRow, error)
	ClaimAnnouncements(ctx context.Context) ([]db.ClaimAnnouncementsToPushRow, error)
	ReleaseAnnouncements(ctx context.Context, ids []pgtype.UUID) error
}

// Sessions devolve a sessão ativa de cada usuário na aplicação.
type Sessions interface {
	GetSessions(ctx context.Context, userIDs []string, aud string) (map[string]string, error)
}

type Sender interface {
	Send(ctx context.Context, messages []domain.Message) ([]domain.Ticket, error)
	Receipts(ctx context.Context, ids []string) (map[string]domain.Receipt, error)
}

type Service struct {
	repo     Repository
	sessions Sessions
	sender   Sender
}

func NewService(repo Repository, sessions Sessions, sender Sender) *Service {
	return &Service{repo: repo, sessions: sessions, sender: sender}
}

// RegisterToken guarda o aparelho em que o usuário está logado no app.
func (s *Service) RegisterToken(ctx context.Context, userID uuid.UUID, aud, sessionID string, req domain.RegisterPushTokenRequest) error {
	if aud != jwt.AudienceApp || sessionID == "" {
		return ErrAppOnly
	}
	if !isExpoToken(req.Token) {
		return ErrInvalidToken
	}
	return s.repo.SaveToken(ctx, db.UpsertPushTokenParams{
		UserID:    pgconv.ParseUUIDToPgType(userID),
		Token:     req.Token,
		Platform:  req.Platform,
		SessionID: sessionID,
	})
}

func isExpoToken(token string) bool {
	return strings.HasSuffix(token, "]") &&
		(strings.HasPrefix(token, "ExponentPushToken[") || strings.HasPrefix(token, "ExpoPushToken["))
}

// DispatchAnnouncements notifica os avisos que entraram no ar desde a última
// execução, venham do app, do web, do painel adm ou dos jobs. Devolve quantas
// notificações a Expo aceitou.
func (s *Service) DispatchAnnouncements(ctx context.Context) (int, error) {
	announcements, err := s.repo.ClaimAnnouncements(ctx)
	if err != nil {
		return 0, fmt.Errorf("buscando avisos para notificar: %w", err)
	}
	if len(announcements) == 0 {
		return 0, nil
	}

	messages, err := s.buildMessages(ctx, announcements)
	if err != nil {
		s.release(ctx, announcements)
		return 0, err
	}

	sent, err := s.send(ctx, messages)
	// Só volta para a fila se ninguém recebeu: reenviar repetiria a
	// notificação para quem já a recebeu.
	if sent == 0 && errors.Is(err, client.ErrTemporary) {
		s.release(ctx, announcements)
	}
	return sent, err
}

func (s *Service) buildMessages(ctx context.Context, announcements []db.ClaimAnnouncementsToPushRow) ([]domain.Message, error) {
	seen := map[pgtype.UUID]bool{}
	var companyIDs []pgtype.UUID
	for _, a := range announcements {
		if !seen[a.CompanyID] {
			seen[a.CompanyID] = true
			companyIDs = append(companyIDs, a.CompanyID)
		}
	}

	rows, err := s.repo.ListTokensByCompanies(ctx, companyIDs)
	if err != nil {
		return nil, fmt.Errorf("buscando aparelhos: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	userIDs := make([]string, len(rows))
	for i, row := range rows {
		userIDs[i] = pgconv.PgUUIDToUUID(row.UserID).String()
	}
	sessions, err := s.sessions.GetSessions(ctx, userIDs, jwt.AudienceApp)
	if err != nil {
		return nil, fmt.Errorf("conferindo sessões: %w", err)
	}

	// Quem saiu do app ou entrou em outro aparelho não recebe neste
	tokens := map[pgtype.UUID][]string{}
	for i, row := range rows {
		if row.SessionID != "" && sessions[userIDs[i]] == row.SessionID {
			tokens[row.CompanyID] = append(tokens[row.CompanyID], row.Token)
		}
	}

	var messages []domain.Message
	for _, a := range announcements {
		for _, token := range tokens[a.CompanyID] {
			messages = append(messages, domain.Message{
				To:    token,
				Title: a.Title,
				Body:  truncate(a.Content, maxBodyRunes),
				Data: map[string]string{
					"type":            "announcement",
					"announcement_id": pgconv.PgUUIDToUUID(a.ID).String(),
				},
				Sound:     "default",
				Priority:  "high",
				ChannelID: announcementsChannel,
				TTL:       int(messageTTL.Seconds()),
			})
		}
	}
	return messages, nil
}

func (s *Service) send(ctx context.Context, messages []domain.Message) (int, error) {
	sent := 0
	var errs []error
	var dead []string
	tickets := map[string]string{} // id do ticket -> token

	for start := 0; start < len(messages); start += client.MaxMessages {
		batch := messages[start:min(start+client.MaxMessages, len(messages))]
		result, err := s.sender.Send(ctx, batch)
		if err != nil {
			errs = append(errs, fmt.Errorf("enviando notificações: %w", err))
			continue
		}
		for i, ticket := range result {
			switch {
			case ticket.Status == "ok":
				sent++
				tickets[ticket.ID] = batch[i].To
			case ticket.Details.Error == domain.ErrorDeviceNotRegistered:
				dead = append(dead, batch[i].To)
			default:
				log.Error().Str("erro", ticket.Details.Error).Str("mensagem", ticket.Message).Msg("Notificação recusada pela Expo")
			}
		}
	}

	s.deleteTokens(ctx, dead)
	if len(tickets) > 0 {
		time.AfterFunc(receiptDelay, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			s.checkReceipts(ctx, tickets)
		})
	}
	return sent, errors.Join(errs...)
}

// checkReceipts confere se a Apple/Google entregaram: apaga aparelhos que não
// existem mais e registra erros de configuração (credenciais do FCM ou APNs).
func (s *Service) checkReceipts(ctx context.Context, tickets map[string]string) {
	ids := make([]string, 0, len(tickets))
	for id := range tickets {
		ids = append(ids, id)
	}

	var dead []string
	for start := 0; start < len(ids); start += client.MaxReceipts {
		receipts, err := s.sender.Receipts(ctx, ids[start:min(start+client.MaxReceipts, len(ids))])
		if err != nil {
			log.Error().Err(err).Msg("Falha ao conferir a entrega das notificações")
			continue
		}
		for id, receipt := range receipts {
			switch {
			case receipt.Status == "ok":
			case receipt.Details.Error == domain.ErrorDeviceNotRegistered:
				dead = append(dead, tickets[id])
			default:
				log.Error().Str("erro", receipt.Details.Error).Str("mensagem", receipt.Message).Msg("Notificação não entregue")
			}
		}
	}
	s.deleteTokens(ctx, dead)
}

func (s *Service) deleteTokens(ctx context.Context, tokens []string) {
	if len(tokens) == 0 {
		return
	}
	if err := s.repo.DeleteTokens(ctx, tokens); err != nil {
		log.Error().Err(err).Msg("Falha ao apagar aparelhos sem o app")
	}
}

func (s *Service) release(ctx context.Context, announcements []db.ClaimAnnouncementsToPushRow) {
	ids := make([]pgtype.UUID, len(announcements))
	for i, a := range announcements {
		ids[i] = a.ID
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	if err := s.repo.ReleaseAnnouncements(ctx, ids); err != nil {
		log.Error().Err(err).Msg("Falha ao devolver avisos para a fila de notificações")
	}
}

func truncate(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:limit-1])) + "…"
}
