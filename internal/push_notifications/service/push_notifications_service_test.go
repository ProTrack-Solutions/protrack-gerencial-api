package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/client"
	"github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeRepo struct {
	announcements []db.ClaimAnnouncementsToPushRow
	tokens        []db.ListPushTokensByCompaniesRow
	saved         []db.UpsertPushTokenParams
	deleted       []string
	released      []pgtype.UUID
}

func (f *fakeRepo) SaveToken(_ context.Context, arg db.UpsertPushTokenParams) error {
	f.saved = append(f.saved, arg)
	return nil
}
func (f *fakeRepo) DeleteTokens(_ context.Context, tokens []string) error {
	f.deleted = append(f.deleted, tokens...)
	return nil
}
func (f *fakeRepo) ListTokensByCompanies(context.Context, []pgtype.UUID) ([]db.ListPushTokensByCompaniesRow, error) {
	return f.tokens, nil
}
func (f *fakeRepo) ClaimAnnouncements(context.Context) ([]db.ClaimAnnouncementsToPushRow, error) {
	return f.announcements, nil
}
func (f *fakeRepo) ReleaseAnnouncements(_ context.Context, ids []pgtype.UUID) error {
	f.released = append(f.released, ids...)
	return nil
}

type fakeSessions struct {
	active map[string]string
	err    error
}

func (f fakeSessions) GetSessions(context.Context, []string, string) (map[string]string, error) {
	return f.active, f.err
}

type fakeSender struct {
	batches  [][]domain.Message
	send     func(call int, m domain.Message) (domain.Ticket, error)
	receipts map[string]domain.Receipt
}

func (f *fakeSender) Send(_ context.Context, messages []domain.Message) ([]domain.Ticket, error) {
	f.batches = append(f.batches, messages)
	tickets := make([]domain.Ticket, len(messages))
	for i, m := range messages {
		tickets[i] = domain.Ticket{Status: "ok", ID: m.To}
		if f.send != nil {
			ticket, err := f.send(len(f.batches), m)
			if err != nil {
				return nil, err
			}
			tickets[i] = ticket
		}
	}
	return tickets, nil
}
func (f *fakeSender) Receipts(context.Context, []string) (map[string]domain.Receipt, error) {
	return f.receipts, nil
}

func pg(id uuid.UUID) pgtype.UUID { return pgconv.ParseUUIDToPgType(id) }

// scenario: um aviso da empresa e n usuários dela logados no app.
func scenario(n int) (*fakeRepo, fakeSessions, uuid.UUID) {
	company := uuid.New()
	repo := &fakeRepo{announcements: []db.ClaimAnnouncementsToPushRow{
		{ID: pg(uuid.New()), CompanyID: pg(company), Title: "Inventário", Content: "Sábado às 8h"},
	}}
	sessions := fakeSessions{active: map[string]string{}}
	for i := range n {
		user := uuid.New()
		sid := fmt.Sprintf("sid-%d", i)
		repo.tokens = append(repo.tokens, db.ListPushTokensByCompaniesRow{
			CompanyID: pg(company), UserID: pg(user), Token: fmt.Sprintf("t%d", i), SessionID: sid,
		})
		sessions.active[user.String()] = sid
	}
	return repo, sessions, company
}

func TestDispatch_OnlyActiveSessionsOfTheCompany(t *testing.T) {
	repo, sessions, _ := scenario(3)
	// t1 entrou em outro aparelho; t2 saiu do app
	sessions.active[pgconv.PgUUIDToUUID(repo.tokens[1].UserID).String()] = "outra"
	delete(sessions.active, pgconv.PgUUIDToUUID(repo.tokens[2].UserID).String())
	// Aviso de outra empresa não chega aos usuários desta
	repo.announcements = append(repo.announcements, db.ClaimAnnouncementsToPushRow{ID: pg(uuid.New()), CompanyID: pg(uuid.New()), Title: "Outra"})
	sender := &fakeSender{}

	sent, err := NewService(repo, sessions, sender).DispatchAnnouncements(context.Background())
	if err != nil || sent != 1 || len(sender.batches) != 1 {
		t.Fatalf("sent = %d, err = %v, lotes = %d", sent, err, len(sender.batches))
	}
	m := sender.batches[0][0]
	if m.To != "t0" || m.Title != "Inventário" || m.Data["announcement_id"] != pgconv.PgUUIDToUUID(repo.announcements[0].ID).String() {
		t.Fatalf("mensagem = %+v", m)
	}
}

func TestDispatch_SplitsBatches(t *testing.T) {
	repo, sessions, _ := scenario(250)
	sender := &fakeSender{}
	sent, err := NewService(repo, sessions, sender).DispatchAnnouncements(context.Background())
	if err != nil || sent != 250 || len(sender.batches) != 3 || len(sender.batches[2]) != 50 {
		t.Fatalf("sent = %d, err = %v, lotes = %d", sent, err, len(sender.batches))
	}
}

func TestDispatch_DeletesDeadTokens(t *testing.T) {
	repo, sessions, _ := scenario(2)
	sender := &fakeSender{send: func(_ int, m domain.Message) (domain.Ticket, error) {
		if m.To == "t1" {
			return domain.Ticket{Status: "error", Details: domain.ErrorDetails{Error: domain.ErrorDeviceNotRegistered}}, nil
		}
		return domain.Ticket{Status: "ok", ID: "x"}, nil
	}}
	if _, err := NewService(repo, sessions, sender).DispatchAnnouncements(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.deleted) != 1 || repo.deleted[0] != "t1" {
		t.Fatalf("apagados = %v", repo.deleted)
	}
}

func TestDispatch_ReleasesOnlyWhenNothingWasSent(t *testing.T) {
	down := fmt.Errorf("%w: status 503", client.ErrTemporary)
	cases := []struct {
		name     string
		users    int
		send     func(call int, m domain.Message) (domain.Ticket, error)
		sessErr  error
		released int
	}{
		{"expo fora do ar", 1, func(int, domain.Message) (domain.Ticket, error) { return domain.Ticket{}, down }, nil, 1},
		{"erro definitivo", 1, func(int, domain.Message) (domain.Ticket, error) { return domain.Ticket{}, errors.New("recusado") }, nil, 0},
		{"falha no segundo lote", 150, func(call int, m domain.Message) (domain.Ticket, error) {
			if call == 2 {
				return domain.Ticket{}, down
			}
			return domain.Ticket{Status: "ok", ID: m.To}, nil
		}, nil, 0},
		{"redis fora do ar", 1, nil, errors.New("redis"), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, sessions, _ := scenario(tc.users)
			sessions.err = tc.sessErr
			_, err := NewService(repo, sessions, &fakeSender{send: tc.send}).DispatchAnnouncements(context.Background())
			if err == nil || len(repo.released) != tc.released {
				t.Fatalf("err = %v, devolvidos = %d", err, len(repo.released))
			}
		})
	}
}

func TestCheckReceipts_DeletesUninstalled(t *testing.T) {
	repo := &fakeRepo{}
	sender := &fakeSender{receipts: map[string]domain.Receipt{
		"a": {Status: "ok"},
		"b": {Status: "error", Details: domain.ErrorDetails{Error: domain.ErrorDeviceNotRegistered}},
		"c": {Status: "error", Details: domain.ErrorDetails{Error: "InvalidCredentials"}},
	}}
	NewService(repo, fakeSessions{}, sender).checkReceipts(context.Background(), map[string]string{"a": "ta", "b": "tb", "c": "tc"})
	if len(repo.deleted) != 1 || repo.deleted[0] != "tb" {
		t.Fatalf("apagados = %v", repo.deleted)
	}
}

func TestRegisterToken(t *testing.T) {
	const token = "ExponentPushToken[abc]"
	cases := []struct {
		name, aud, sid, token string
		want                  error
	}{
		{"ok", jwt.AudienceApp, "s", token, nil},
		{"web", jwt.AudienceWeb, "s", token, ErrAppOnly},
		{"sem sessão (demo)", jwt.AudienceApp, "", token, ErrAppOnly},
		{"token inválido", jwt.AudienceApp, "s", "abc", ErrInvalidToken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			err := NewService(repo, fakeSessions{}, &fakeSender{}).RegisterToken(context.Background(), uuid.New(), tc.aud, tc.sid,
				domain.RegisterPushTokenRequest{Token: tc.token, Platform: "ios"})
			if !errors.Is(err, tc.want) || (len(repo.saved) == 1) != (tc.want == nil) {
				t.Fatalf("err = %v, salvos = %d", err, len(repo.saved))
			}
		})
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("  curto ", 10); got != "curto" {
		t.Fatalf("got %q", got)
	}
	if got := truncate(strings.Repeat("ç", 400), 300); utf8.RuneCountInString(got) != 300 || !strings.HasSuffix(got, "…") {
		t.Fatalf("got %d runas", utf8.RuneCountInString(got))
	}
}
