package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/llm"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	reportsDomain "github.com/ProTrack-Solutions/protrack-api/internal/reports/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeStore struct {
	inserted  []db.InsertAssistantInteractionParams
	feedback  []db.SetAssistantFeedbackParams
	id        uuid.UUID
	insertErr error
	rows      int64
}

func (f *fakeStore) InsertAssistantInteraction(_ context.Context, arg db.InsertAssistantInteractionParams) (pgtype.UUID, error) {
	f.inserted = append(f.inserted, arg)
	return pgconv.ParseUUIDToPgType(f.id), f.insertErr
}

func (f *fakeStore) SetAssistantFeedback(_ context.Context, arg db.SetAssistantFeedbackParams) (int64, error) {
	f.feedback = append(f.feedback, arg)
	return f.rows, nil
}

func storeService(l llm.Client, store InteractionStore) *Service {
	r := &fakeReports{now: time.Now(), reports: map[reportsDomain.ReportType]reportsDomain.Report{
		reportsDomain.ReportInventory: inventoryReport(),
	}}
	return NewService(l, Deps{Reports: r, Settings: fakeSettings{v: 5}, Interactions: store}, Config{Timeout: 5 * time.Second})
}

func TestChat_RecordsInteraction(t *testing.T) {
	store := &fakeStore{id: uuid.New()}
	l := &fakeLLM{replies: []llm.Message{
		toolCall("produtos_estoque_baixo", `{}`),
		{Role: llm.RoleAssistant, Content: "São 2 produtos."},
	}}
	company, user := uuid.New(), uuid.New()

	resp, err := storeService(l, store).Chat(context.Background(), company, user, userChat("estoque baixo?"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.InteractionID != store.id.String() {
		t.Fatalf("interaction_id = %q", resp.InteractionID)
	}
	if len(store.inserted) != 1 {
		t.Fatalf("esperava 1 registro, teve %d", len(store.inserted))
	}
	got := store.inserted[0]
	// Grava a pergunta como o usuário escreveu, sem o prefixo de contexto
	if got.Question != "estoque baixo?" || got.Answer != "São 2 produtos." || got.Rounds != 2 || got.Error.Valid {
		t.Fatalf("registro = %+v", got)
	}
	if pgconv.PgUUIDToUUID(got.CompanyID) != company || pgconv.PgUUIDToUUID(got.UserID) != user {
		t.Fatal("empresa/usuário errados no registro")
	}
	var tools []domain.ToolUsage
	if err := json.Unmarshal([]byte(got.Tools), &tools); err != nil || len(tools) != 1 || tools[0].Name != "produtos_estoque_baixo" {
		t.Fatalf("tools = %s (%v)", got.Tools, err)
	}
}

func TestChat_RecordsFailures(t *testing.T) {
	store := &fakeStore{id: uuid.New()}
	_, err := storeService(&fakeLLM{}, store).Chat(context.Background(), uuid.New(), uuid.New(), userChat("oi"))
	if !errors.Is(err, domain.ErrAssistantUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if len(store.inserted) != 1 || !store.inserted[0].Error.Valid || store.inserted[0].Question != "oi" {
		t.Fatalf("falha deveria ser registrada: %+v", store.inserted)
	}
}

func TestChat_StoreFailureDoesNotBreakAnswer(t *testing.T) {
	store := &fakeStore{insertErr: errors.New("banco fora")}
	l := &fakeLLM{replies: []llm.Message{{Role: llm.RoleAssistant, Content: "Oi!"}}}
	resp, err := storeService(l, store).Chat(context.Background(), uuid.New(), uuid.Nil, userChat("oi"))
	if err != nil || resp.Reply != "Oi!" || resp.InteractionID != "" {
		t.Fatalf("resposta deveria sair mesmo sem registrar: %+v %v", resp, err)
	}
	if store.inserted[0].UserID.Valid {
		t.Fatal("sem usuário, user_id deveria ir nulo")
	}
}

func TestFeedback(t *testing.T) {
	store := &fakeStore{rows: 1}
	s := storeService(&fakeLLM{}, store)
	id := uuid.New()

	if err := s.Feedback(context.Background(), uuid.New(), uuid.New(), id, domain.FeedbackRequest{Rating: "down", Comment: "  números errados "}); err != nil {
		t.Fatal(err)
	}
	f := store.feedback[0]
	if f.Feedback.Int16 != -1 || f.FeedbackComment.String != "números errados" || pgconv.PgUUIDToUUID(f.ID) != id {
		t.Fatalf("feedback = %+v", f)
	}

	if err := s.Feedback(context.Background(), uuid.New(), uuid.New(), id, domain.FeedbackRequest{Rating: "up"}); err != nil {
		t.Fatal(err)
	}
	if store.feedback[1].Feedback.Int16 != 1 || store.feedback[1].FeedbackComment.Valid {
		t.Fatalf("👍 sem comentário = %+v", store.feedback[1])
	}

	// Resposta de outra empresa/usuário: o UPDATE não acha nada
	store.rows = 0
	if err := s.Feedback(context.Background(), uuid.New(), uuid.New(), id, domain.FeedbackRequest{Rating: "up"}); !errors.Is(err, domain.ErrInteractionNotFound) {
		t.Fatalf("err = %v", err)
	}
}
