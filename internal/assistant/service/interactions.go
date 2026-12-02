package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/llm"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/rs/zerolog/log"
)

// InteractionStore grava cada pergunta e o feedback (tabela assistant_interactions)
type InteractionStore interface {
	InsertAssistantInteraction(ctx context.Context, arg db.InsertAssistantInteractionParams) (pgtype.UUID, error)
	SetAssistantFeedback(ctx context.Context, arg db.SetAssistantFeedbackParams) (int64, error)
}

// O registro não pode atrasar nem derrubar a resposta: contexto próprio
// (grava mesmo se o usuário fechou a tela) e tempo curto
const recordTimeout = 5 * time.Second

type interaction struct {
	companyID uuid.UUID
	userID    uuid.UUID
	question  string
	resp      domain.ChatResponse
	tools     []domain.ToolUsage
	rounds    int
	stats     llm.Stats
	err       error
}

// record grava a pergunta e devolve o id para o 👍/👎 ("" se não gravou)
func (s *Service) record(in interaction) string {
	if s.interactions == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), recordTimeout)
	defer cancel()

	tools := in.tools
	if tools == nil {
		tools = []domain.ToolUsage{}
	}
	toolsJSON, err := json.Marshal(tools)
	if err != nil {
		toolsJSON = []byte("[]")
	}

	arg := db.InsertAssistantInteractionParams{
		CompanyID:    pgconv.ParseUUIDToPgType(in.companyID),
		Question:     in.question,
		Answer:       in.resp.Reply,
		Tools:        string(toolsJSON),
		Model:        s.llm.Model(),
		DurationMs:   clampInt32(in.resp.DurationMs),
		Rounds:       clampInt32(int64(in.rounds)),
		PromptTokens: clampInt32(int64(in.stats.PromptTokens)),
		CachedTokens: clampInt32(int64(in.stats.CachedTokens)),
		OutputTokens: clampInt32(int64(in.stats.OutputTokens)),
	}
	if in.userID != uuid.Nil {
		arg.UserID = pgconv.ParseUUIDToPgType(in.userID)
	}
	if in.err != nil {
		arg.Error = pgtype.Text{String: in.err.Error(), Valid: true}
	}

	id, err := s.interactions.InsertAssistantInteraction(ctx, arg)
	if err != nil {
		log.Warn().Err(err).Msg("assistant: não foi possível registrar a pergunta")
		return ""
	}
	return pgconv.PgUUIDToUUID(id).String()
}

// Feedback grava o 👍/👎 de uma resposta. Só quem perguntou pode avaliar.
func (s *Service) Feedback(ctx context.Context, companyID, userID, interactionID uuid.UUID, req domain.FeedbackRequest) error {
	if s.interactions == nil {
		return domain.ErrInteractionNotFound
	}
	var value int16 = 1
	if req.Rating == "down" {
		value = -1
	}
	arg := db.SetAssistantFeedbackParams{
		Feedback:  pgtype.Int2{Int16: value, Valid: true},
		ID:        pgconv.ParseUUIDToPgType(interactionID),
		CompanyID: pgconv.ParseUUIDToPgType(companyID),
		UserID:    pgconv.ParseUUIDToPgType(userID),
	}
	if c := strings.TrimSpace(req.Comment); c != "" {
		arg.FeedbackComment = pgtype.Text{String: c, Valid: true}
	}
	rows, err := s.interactions.SetAssistantFeedback(ctx, arg)
	if err != nil {
		return fmt.Errorf("gravando feedback: %w", err)
	}
	if rows == 0 {
		return domain.ErrInteractionNotFound
	}
	return nil
}

func clampInt32(v int64) int32 {
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	if v < 0 {
		return 0
	}
	return int32(v)
}
