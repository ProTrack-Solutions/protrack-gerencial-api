package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	metaDomain "github.com/ProTrack-Solutions/protrack-api/internal/meta_whatsapp/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/meta_whatsapp/eligibility"
	"github.com/ProTrack-Solutions/protrack-api/internal/shared/events"
	"github.com/ProTrack-Solutions/protrack-api/internal/whatsapp_automations/client"
	"github.com/ProTrack-Solutions/protrack-api/internal/whatsapp_automations/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// fakeRepo embute a interface: método não sobrescrito entra em pânico (nil).
type fakeRepo struct {
	Repository

	templates   map[uuid.UUID]db.WhatsappTemplate
	mode        db.WhatsappMode
	automations []db.ListDueBirthdayAutomationsRow
	customers   []db.ListBirthdayCustomersRow
	dispatched  map[string]bool
	finished    []db.FinishAutomationDispatchParams
	upserted    *db.UpsertCompanyAutomationParams
	created     *db.CreatePlatformTemplateParams
	statusSet   *db.UpdateTemplateMetaStatusParams
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{templates: map[uuid.UUID]db.WhatsappTemplate{}, mode: "platform_shared", dispatched: map[string]bool{}}
}

func (f *fakeRepo) GetTemplateByID(_ context.Context, id pgtype.UUID) (db.WhatsappTemplate, error) {
	t, ok := f.templates[pgconv.PgUUIDToUUID(id)]
	if !ok {
		return db.WhatsappTemplate{}, pgx.ErrNoRows
	}
	return t, nil
}

func (f *fakeRepo) GetTemplateByMetaID(_ context.Context, metaID pgtype.Text) (db.WhatsappTemplate, error) {
	for _, t := range f.templates {
		if t.MetaTemplateID.String == metaID.String {
			return t, nil
		}
	}
	return db.WhatsappTemplate{}, pgx.ErrNoRows
}

func (f *fakeRepo) GetCompanyWhatsAppConfig(context.Context, pgtype.UUID) (db.CompanyWhatsappConfig, error) {
	if f.mode == "" {
		return db.CompanyWhatsappConfig{}, pgx.ErrNoRows
	}
	return db.CompanyWhatsappConfig{Mode: f.mode}, nil
}

func (f *fakeRepo) UpsertCompanyAutomation(_ context.Context, arg db.UpsertCompanyAutomationParams) (db.WhatsappAutomation, error) {
	f.upserted = &arg
	return db.WhatsappAutomation{
		ID: pgconv.ParseUUIDToPgType(uuid.New()), CompanyID: arg.CompanyID, TriggerType: arg.TriggerType,
		TemplateID: arg.TemplateID, StaticValues: arg.StaticValues, SendHour: arg.SendHour, IsActive: arg.IsActive,
	}, nil
}

func (f *fakeRepo) CreatePlatformTemplate(_ context.Context, arg db.CreatePlatformTemplateParams) (db.WhatsappTemplate, error) {
	f.created = &arg
	return db.WhatsappTemplate{
		ID: pgconv.ParseUUIDToPgType(uuid.New()), MetaTemplateName: arg.MetaTemplateName, Category: arg.Category,
		MetaApprovalStatus: arg.MetaApprovalStatus, Variables: arg.Variables, AllowedTriggers: arg.AllowedTriggers,
		MetaTemplateID: arg.MetaTemplateID, IsActive: true,
	}, nil
}

func (f *fakeRepo) UpdateTemplateMetaStatus(_ context.Context, arg db.UpdateTemplateMetaStatusParams) (db.WhatsappTemplate, error) {
	f.statusSet = &arg
	t := f.templates[pgconv.PgUUIDToUUID(arg.ID)]
	t.MetaApprovalStatus = arg.MetaApprovalStatus
	return t, nil
}

func (f *fakeRepo) ListDueBirthdayAutomations(context.Context) ([]db.ListDueBirthdayAutomationsRow, error) {
	return f.automations, nil
}

func (f *fakeRepo) ListBirthdayCustomers(context.Context, db.ListBirthdayCustomersParams) ([]db.ListBirthdayCustomersRow, error) {
	return f.customers, nil
}

func (f *fakeRepo) CreateAutomationDispatch(_ context.Context, arg db.CreateAutomationDispatchParams) (db.WhatsappAutomationDispatch, error) {
	key := pgconv.PgUUIDToUUID(arg.AutomationID).String() + pgconv.PgUUIDToUUID(arg.CustomerID).String()
	if f.dispatched[key] {
		return db.WhatsappAutomationDispatch{}, pgx.ErrNoRows
	}
	f.dispatched[key] = true
	return db.WhatsappAutomationDispatch{ID: pgconv.ParseUUIDToPgType(uuid.New())}, nil
}

func (f *fakeRepo) FinishAutomationDispatch(_ context.Context, arg db.FinishAutomationDispatchParams) error {
	f.finished = append(f.finished, arg)
	return nil
}

type fakeMeta struct {
	created client.MetaTemplate
	err     error
}

func (m fakeMeta) CreateTemplate(context.Context, string, string, domain.CreatePlatformTemplateRequest) (client.MetaTemplate, error) {
	return m.created, m.err
}
func (m fakeMeta) GetTemplate(context.Context, string, string) (client.MetaTemplate, error) {
	return m.created, m.err
}

type fakeSender struct {
	got *metaDomain.SendMessageRequest
	err error
}

func (s *fakeSender) SendMessage(_ context.Context, _ uuid.UUID, req metaDomain.SendMessageRequest) (*metaDomain.Message, error) {
	s.got = &req
	return &metaDomain.Message{ID: uuid.New()}, s.err
}

type fakeEligibility struct{ allowed bool }

func (e fakeEligibility) Check(context.Context, uuid.UUID) (eligibility.Result, error) {
	return eligibility.Result{Allowed: e.allowed, Reason: "bloqueado"}, nil
}

type fakePublisher struct{ bodies [][]byte }

func (p *fakePublisher) Publish(_ context.Context, _ string, body []byte) error {
	p.bodies = append(p.bodies, body)
	return nil
}

func catalogTemplate(id uuid.UUID, vars string, triggers ...string) db.WhatsappTemplate {
	return db.WhatsappTemplate{
		ID: pgconv.ParseUUIDToPgType(id), MetaTemplateName: "aniversario", LanguageCode: "pt_BR",
		Category: "marketing", Variables: vars, AllowedTriggers: triggers,
		MetaApprovalStatus: "approved", IsActive: true,
	}
}

func newService(repo *fakeRepo, sender *fakeSender, elig bool, pub *fakePublisher) *Service {
	return NewService(repo, fakeMeta{}, sender, fakeEligibility{allowed: elig}, pub, "waba", "token")
}

func TestUpsertAutomation(t *testing.T) {
	company, user := uuid.New(), uuid.New()
	tplID, billingID, ownID := uuid.New(), uuid.New(), uuid.New()

	repo := newFakeRepo()
	repo.templates[tplID] = catalogTemplate(tplID, `["customer_first_name","custom_text"]`, "birthday")
	repo.templates[billingID] = catalogTemplate(billingID, `["customer_name"]`, "sale_overdue")
	own := catalogTemplate(ownID, `["customer_first_name"]`)
	own.CompanyID = pgconv.ParseUUIDToPgType(company)
	repo.templates[ownID] = own
	svc := newService(repo, &fakeSender{}, true, &fakePublisher{})
	ctx := context.Background()

	t.Run("catálogo com finalidade", func(t *testing.T) {
		res, err := svc.UpsertAutomation(ctx, company, user, "birthday", domain.UpsertAutomationRequest{
			TemplateID: tplID, SendHour: 9, IsActive: true, StaticValues: map[string]string{"custom_text": "10%"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.StaticValues["custom_text"] != "10%" || repo.upserted.TriggerType != "birthday" {
			t.Fatalf("automação inesperada: %+v", res)
		}
	})

	t.Run("template de cobrança no aniversário", func(t *testing.T) {
		_, err := svc.UpsertAutomation(ctx, company, user, "birthday", domain.UpsertAutomationRequest{TemplateID: billingID, SendHour: 9})
		if !errors.Is(err, ErrTemplateNotUsable) {
			t.Fatalf("esperava ErrTemplateNotUsable, veio %v", err)
		}
	})

	t.Run("template pendente", func(t *testing.T) {
		pending := catalogTemplate(uuid.New(), `[]`, "birthday")
		pending.MetaApprovalStatus = "pending"
		repo.templates[pgconv.PgUUIDToUUID(pending.ID)] = pending
		_, err := svc.UpsertAutomation(ctx, company, user, "birthday", domain.UpsertAutomationRequest{TemplateID: pgconv.PgUUIDToUUID(pending.ID), SendHour: 9})
		if !errors.Is(err, ErrTemplateNotUsable) {
			t.Fatalf("esperava ErrTemplateNotUsable, veio %v", err)
		}
	})

	t.Run("conta própria não usa o catálogo", func(t *testing.T) {
		repo.mode = "own_waba"
		defer func() { repo.mode = "platform_shared" }()
		_, err := svc.UpsertAutomation(ctx, company, user, "birthday", domain.UpsertAutomationRequest{
			TemplateID: tplID, SendHour: 9, StaticValues: map[string]string{"custom_text": "x"},
		})
		if !errors.Is(err, ErrOwnWABANoTemplates) {
			t.Fatalf("esperava ErrOwnWABANoTemplates, veio %v", err)
		}
		if _, err := svc.UpsertAutomation(ctx, company, user, "birthday", domain.UpsertAutomationRequest{TemplateID: ownID, SendHour: 9}); err != nil {
			t.Fatalf("template próprio deveria servir: %v", err)
		}
	})

	t.Run("conta da ProTrack não usa template próprio", func(t *testing.T) {
		_, err := svc.UpsertAutomation(ctx, company, user, "birthday", domain.UpsertAutomationRequest{TemplateID: ownID, SendHour: 9})
		if !errors.Is(err, ErrTemplateNotUsable) {
			t.Fatalf("esperava ErrTemplateNotUsable, veio %v", err)
		}
	})

	t.Run("gatilho ainda não suportado", func(t *testing.T) {
		_, err := svc.UpsertAutomation(ctx, company, user, "sale_overdue", domain.UpsertAutomationRequest{TemplateID: billingID})
		if !errors.Is(err, domain.ErrTriggerNotSupported) {
			t.Fatalf("esperava ErrTriggerNotSupported, veio %v", err)
		}
	})

	t.Run("gatilho inválido", func(t *testing.T) {
		_, err := svc.UpsertAutomation(ctx, company, user, "natal", domain.UpsertAutomationRequest{})
		if !errors.Is(err, ErrInvalidTrigger) {
			t.Fatalf("esperava ErrInvalidTrigger, veio %v", err)
		}
	})
}

func TestRunBirthdayAutomations(t *testing.T) {
	company, tplID, autoID := uuid.New(), uuid.New(), uuid.New()
	repo := newFakeRepo()
	repo.templates[tplID] = catalogTemplate(tplID, `["customer_first_name","custom_text"]`, "birthday")
	repo.automations = []db.ListDueBirthdayAutomationsRow{{
		ID: pgconv.ParseUUIDToPgType(autoID), CompanyID: pgconv.ParseUUIDToPgType(company),
		TemplateID: pgconv.ParseUUIDToPgType(tplID), StaticValues: `{"custom_text":"10%"}`,
		CompanyName: "Loja", LocalDate: pgconv.ToPgDate(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)),
	}}
	repo.customers = []db.ListBirthdayCustomersRow{
		{ID: pgconv.ParseUUIDToPgType(uuid.New()), FullName: "MARIA SOUZA", Phone: "(11) 98888-7777"},
		{ID: pgconv.ParseUUIDToPgType(uuid.New()), FullName: "Sem Telefone", Phone: "123"},
	}
	pub := &fakePublisher{}
	svc := newService(repo, &fakeSender{}, true, pub)

	res, err := svc.RunBirthdayAutomations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Queued != 1 || res.Skipped != 1 || len(pub.bodies) != 1 {
		t.Fatalf("resultado inesperado: %+v (publicados %d)", res, len(pub.bodies))
	}

	var ev events.WhatsAppAutomation
	if err := json.Unmarshal(pub.bodies[0], &ev); err != nil {
		t.Fatal(err)
	}
	if ev.RecipientPhone != "5511988887777" || ev.Values["customer_first_name"] != "Maria" || ev.Values["custom_text"] != "10%" || ev.Values["company_name"] != "Loja" {
		t.Fatalf("evento inesperado: %+v", ev)
	}

	// Segunda execução no mesmo dia não repete.
	res, _ = svc.RunBirthdayAutomations(context.Background())
	if res.Queued != 0 || len(pub.bodies) != 1 {
		t.Fatalf("segunda execução repetiu mensagens: %+v", res)
	}
}

func TestRunBirthdayAutomations_NotEligible(t *testing.T) {
	repo := newFakeRepo()
	repo.automations = []db.ListDueBirthdayAutomationsRow{{CompanyID: pgconv.ParseUUIDToPgType(uuid.New())}}
	pub := &fakePublisher{}
	res, err := newService(repo, &fakeSender{}, false, pub).RunBirthdayAutomations(context.Background())
	if err != nil || res.Skipped != 1 || len(pub.bodies) != 0 {
		t.Fatalf("empresa inelegível não deveria enviar: %+v %v", res, err)
	}
}

func TestProcessDispatch(t *testing.T) {
	tplID := uuid.New()
	repo := newFakeRepo()
	tpl := catalogTemplate(tplID, `["customer_first_name","custom_text"]`, "birthday")
	tpl.HeaderVariable = pgconv.ParseStringToPgText("company_name")
	repo.templates[tplID] = tpl
	sender := &fakeSender{}
	svc := newService(repo, sender, true, &fakePublisher{})

	err := svc.ProcessDispatch(context.Background(), events.WhatsAppAutomation{
		DispatchID: uuid.New(), CompanyID: uuid.New(), TemplateID: tplID, RecipientPhone: "5511988887777",
		Values: map[string]string{"customer_first_name": "Maria", "custom_text": "10%", "company_name": "Loja"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sender.got.TemplateName != "aniversario" || sender.got.Category != "marketing" ||
		sender.got.Variables["1"] != "Maria" || sender.got.Variables["2"] != "10%" || sender.got.HeaderVariables["1"] != "Loja" {
		t.Fatalf("envio inesperado: %+v", sender.got)
	}
	if len(repo.finished) != 1 || repo.finished[0].Status != "sent" || !repo.finished[0].WhatsappMessageID.Valid {
		t.Fatalf("dispatch não marcado como enviado: %+v", repo.finished)
	}

	sender.err = errors.New("meta fora")
	if err := svc.ProcessDispatch(context.Background(), events.WhatsAppAutomation{DispatchID: uuid.New(), TemplateID: tplID}); err == nil {
		t.Fatal("esperava erro")
	}
	if last := repo.finished[len(repo.finished)-1]; last.Status != "failed" || last.Error.String != "meta fora" {
		t.Fatalf("dispatch não marcado como falho: %+v", last)
	}
}

func TestCreatePlatformTemplate(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeMeta{created: client.MetaTemplate{ID: "123", Status: "pending", Category: "marketing"}}, &fakeSender{}, fakeEligibility{}, &fakePublisher{}, "waba", "token")

	res, err := svc.CreatePlatformTemplate(context.Background(), domain.CreatePlatformTemplateRequest{
		Name: "aniversario_simples", Category: "marketing",
		BodyText:        "Parabéns, {{1}}! Um abraço da equipe.",
		Variables:       []domain.Variable{domain.VarCustomerFirstName},
		AllowedTriggers: []domain.Trigger{domain.TriggerBirthday},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "pending" || repo.created.MetaTemplateID.String != "123" || repo.created.Variables != `["customer_first_name"]` || repo.created.LanguageCode != "pt_BR" {
		t.Fatalf("template salvo inesperado: %+v", repo.created)
	}

	noWaba := NewService(repo, fakeMeta{}, &fakeSender{}, fakeEligibility{}, &fakePublisher{}, "", "token")
	_, err = noWaba.CreatePlatformTemplate(context.Background(), domain.CreatePlatformTemplateRequest{
		Name: "x", Category: "utility", BodyText: "Olá, tudo bem?", AllowedTriggers: []domain.Trigger{domain.TriggerBirthday},
	})
	if !errors.Is(err, ErrMetaNotConfigured) {
		t.Fatalf("esperava ErrMetaNotConfigured, veio %v", err)
	}

	rejecting := NewService(repo, fakeMeta{err: errors.New("nome duplicado")}, &fakeSender{}, fakeEligibility{}, &fakePublisher{}, "waba", "token")
	_, err = rejecting.CreatePlatformTemplate(context.Background(), domain.CreatePlatformTemplateRequest{
		Name: "x", Category: "utility", BodyText: "Olá, tudo bem?", AllowedTriggers: []domain.Trigger{domain.TriggerBirthday},
	})
	if !errors.Is(err, ErrMetaRequest) {
		t.Fatalf("esperava ErrMetaRequest, veio %v", err)
	}
}

func TestHandleTemplateStatusUpdate(t *testing.T) {
	tplID := uuid.New()
	repo := newFakeRepo()
	tpl := catalogTemplate(tplID, `[]`, "birthday")
	tpl.MetaTemplateID = pgconv.ParseStringToPgText("999")
	repo.templates[tplID] = tpl
	svc := newService(repo, &fakeSender{}, true, &fakePublisher{})

	if err := svc.HandleTemplateStatusUpdate(context.Background(), "999", "REJECTED", "INVALID_FORMAT"); err != nil {
		t.Fatal(err)
	}
	if repo.statusSet.MetaApprovalStatus != "rejected" || repo.statusSet.RejectionReason.String != "INVALID_FORMAT" {
		t.Fatalf("status inesperado: %+v", repo.statusSet)
	}

	// Template que não é da ProTrack: ignora sem erro.
	if err := svc.HandleTemplateStatusUpdate(context.Background(), "000", "APPROVED", "NONE"); err != nil {
		t.Fatal(err)
	}
}
