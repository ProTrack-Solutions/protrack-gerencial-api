package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/rs/zerolog/log"
)

var (
	ErrTemplateNotFound   = errors.New("template não encontrado")
	ErrTemplateExists     = errors.New("já existe um template com esse nome e idioma")
	ErrNoMetaTemplateID   = errors.New("o template não tem id da Meta para sincronizar")
	ErrMetaNotConfigured  = errors.New("WABA da ProTrack não configurado (META_WABA_ID / META_ACCESS_TOKEN)")
	ErrTemplateNotUsable  = errors.New("template indisponível para esse gatilho: precisa estar aprovado, ativo e ter essa finalidade")
	ErrAutomationNotFound = errors.New("automação não encontrada")
	ErrInvalidTrigger     = errors.New("gatilho inválido")
	ErrOwnWABANoTemplates = errors.New("conta própria: cadastre templates na sua conta para usar automações")
	ErrMetaRequest        = errors.New("falha na Graph API da Meta")
	ErrCustomerNotFound   = errors.New("cliente não encontrado")
)

// Repository são as queries usadas pelo módulo (*db.Queries implementa).
type Repository interface {
	ListPlatformTemplates(ctx context.Context) ([]db.WhatsappTemplate, error)
	GetPlatformTemplate(ctx context.Context, id pgtype.UUID) (db.WhatsappTemplate, error)
	CreatePlatformTemplate(ctx context.Context, arg db.CreatePlatformTemplateParams) (db.WhatsappTemplate, error)
	UpdatePlatformTemplateInfo(ctx context.Context, arg db.UpdatePlatformTemplateInfoParams) (db.WhatsappTemplate, error)
	SetPlatformTemplateActive(ctx context.Context, arg db.SetPlatformTemplateActiveParams) (db.WhatsappTemplate, error)
	UpdateTemplateMetaStatus(ctx context.Context, arg db.UpdateTemplateMetaStatusParams) (db.WhatsappTemplate, error)
	GetTemplateByMetaID(ctx context.Context, metaTemplateID pgtype.Text) (db.WhatsappTemplate, error)
	GetTemplateByID(ctx context.Context, id pgtype.UUID) (db.WhatsappTemplate, error)
	ListUsableTemplatesForCompany(ctx context.Context, companyID pgtype.UUID) ([]db.WhatsappTemplate, error)

	GetCompanyWhatsAppConfig(ctx context.Context, companyID pgtype.UUID) (db.CompanyWhatsappConfig, error)

	ListCompanyAutomations(ctx context.Context, companyID pgtype.UUID) ([]db.WhatsappAutomation, error)
	GetCompanyAutomation(ctx context.Context, arg db.GetCompanyAutomationParams) (db.WhatsappAutomation, error)
	UpsertCompanyAutomation(ctx context.Context, arg db.UpsertCompanyAutomationParams) (db.WhatsappAutomation, error)
	SetCompanyAutomationActive(ctx context.Context, arg db.SetCompanyAutomationActiveParams) (db.WhatsappAutomation, error)
	ListDueBirthdayAutomations(ctx context.Context) ([]db.ListDueBirthdayAutomationsRow, error)
	ListBirthdayCustomers(ctx context.Context, arg db.ListBirthdayCustomersParams) ([]db.ListBirthdayCustomersRow, error)
	CountBirthdayCustomersInMonth(ctx context.Context, arg db.CountBirthdayCustomersInMonthParams) (db.CountBirthdayCustomersInMonthRow, error)
	CreateAutomationDispatch(ctx context.Context, arg db.CreateAutomationDispatchParams) (db.WhatsappAutomationDispatch, error)
	FinishAutomationDispatch(ctx context.Context, arg db.FinishAutomationDispatchParams) error
	SetCustomerWhatsappOptIn(ctx context.Context, arg db.SetCustomerWhatsappOptInParams) (db.SetCustomerWhatsappOptInRow, error)
}

// MetaTemplates cria e consulta templates na Graph API.
type MetaTemplates interface {
	CreateTemplate(ctx context.Context, wabaID, accessToken string, req domain.CreatePlatformTemplateRequest) (client.MetaTemplate, error)
	GetTemplate(ctx context.Context, metaTemplateID, accessToken string) (client.MetaTemplate, error)
}

// Sender envia a mensagem pelo módulo meta_whatsapp (que registra e cobra).
type Sender interface {
	SendMessage(ctx context.Context, companyId uuid.UUID, req metaDomain.SendMessageRequest) (*metaDomain.Message, error)
}

// Eligibility diz se a empresa pode enviar WhatsApp agora (plano, franquia, configuração).
type Eligibility interface {
	Check(ctx context.Context, companyID uuid.UUID) (eligibility.Result, error)
}

// Publisher publica o envio na fila (RabbitMQ).
type Publisher interface {
	Publish(ctx context.Context, routingKey string, body []byte) error
}

// RoutingKeyAutomation é a routing key dos envios de automação.
const RoutingKeyAutomation = "whatsapp.automacao"

// Custo estimado por mensagem de marketing, em centavos (mesmo placeholder do meta_whatsapp).
const marketingCostCents = 35

type Service struct {
	repo        Repository
	meta        MetaTemplates
	sender      Sender
	eligibility Eligibility
	publisher   Publisher
	wabaID      string
	accessToken string
	now         func() time.Time
}

func NewService(repo Repository, meta MetaTemplates, sender Sender, eligibility Eligibility, publisher Publisher, wabaID, accessToken string) *Service {
	return &Service{
		repo:        repo,
		meta:        meta,
		sender:      sender,
		eligibility: eligibility,
		publisher:   publisher,
		wabaID:      wabaID,
		accessToken: accessToken,
		now:         time.Now,
	}
}

// ---------------------------------------------------------------------------
// Conversões
// ---------------------------------------------------------------------------

func toTemplate(t db.WhatsappTemplate) domain.TemplateResponse {
	var vars []domain.Variable
	_ = json.Unmarshal([]byte(t.Variables), &vars)
	if vars == nil {
		vars = []domain.Variable{}
	}
	triggers := make([]domain.Trigger, 0, len(t.AllowedTriggers))
	for _, tr := range t.AllowedTriggers {
		triggers = append(triggers, domain.Trigger(tr))
	}
	return domain.TemplateResponse{
		ID:              pgconv.PgUUIDToUUID(t.ID),
		CompanyID:       pgconv.PgUUIDToUUIDPtr(t.CompanyID),
		Name:            t.MetaTemplateName,
		DisplayName:     t.DisplayName,
		Description:     t.Description,
		Category:        string(t.Category),
		LanguageCode:    t.LanguageCode,
		HeaderText:      pgconv.ParsePgTextToStringPtr(t.HeaderText),
		HeaderVariable:  pgconv.ParsePgTextToStringPtr(t.HeaderVariable),
		BodyText:        t.BodyText,
		Variables:       vars,
		FooterText:      pgconv.ParsePgTextToStringPtr(t.FooterText),
		AllowedTriggers: triggers,
		Status:          t.MetaApprovalStatus,
		RejectionReason: pgconv.ParsePgTextToStringPtr(t.RejectionReason),
		MetaTemplateID:  pgconv.ParsePgTextToStringPtr(t.MetaTemplateID),
		IsActive:        t.IsActive,
		CreatedAt:       pgconv.PgTimestamptzToTime(t.CreatedAt),
		UpdatedAt:       pgconv.PgTimestamptzToTime(t.UpdatedAt),
	}
}

func toAutomation(a db.WhatsappAutomation) domain.AutomationResponse {
	values := map[string]string{}
	_ = json.Unmarshal([]byte(a.StaticValues), &values)
	return domain.AutomationResponse{
		ID:           pgconv.PgUUIDToUUID(a.ID),
		Trigger:      domain.Trigger(a.TriggerType),
		TemplateID:   pgconv.PgUUIDToUUID(a.TemplateID),
		StaticValues: values,
		SendHour:     int(a.SendHour),
		DaysOffset:   int(a.DaysOffset),
		IsActive:     a.IsActive,
		UpdatedAt:    pgconv.PgTimestamptzToTime(a.UpdatedAt),
	}
}

func triggersToStrings(ts []domain.Trigger) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = string(t)
	}
	return out
}

func notFound(err, target error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return target
	}
	return err
}

// ---------------------------------------------------------------------------
// Catálogo da ProTrack (painel adm)
// ---------------------------------------------------------------------------

func (s *Service) ListPlatformTemplates(ctx context.Context) ([]domain.TemplateResponse, error) {
	rows, err := s.repo.ListPlatformTemplates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.TemplateResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, toTemplate(r))
	}
	return out, nil
}

// CreatePlatformTemplate valida, envia para aprovação no WABA da ProTrack e salva.
func (s *Service) CreatePlatformTemplate(ctx context.Context, req domain.CreatePlatformTemplateRequest) (domain.TemplateResponse, error) {
	req.Normalize()
	if err := req.Validate(); err != nil {
		return domain.TemplateResponse{}, err
	}
	if s.wabaID == "" || s.accessToken == "" {
		return domain.TemplateResponse{}, ErrMetaNotConfigured
	}

	created, err := s.meta.CreateTemplate(ctx, s.wabaID, s.accessToken, req)
	if err != nil {
		return domain.TemplateResponse{}, fmt.Errorf("%w: a Meta recusou o template: %v", ErrMetaRequest, err)
	}

	status := created.Status
	if status == "" {
		status = domain.StatusPending
	}
	category := req.Category
	if created.Category == domain.CategoryMarketing || created.Category == domain.CategoryUtility {
		category = created.Category // a Meta pode recategorizar
	}

	vars, _ := json.Marshal(req.Variables)
	row, err := s.repo.CreatePlatformTemplate(ctx, db.CreatePlatformTemplateParams{
		MetaTemplateName:   req.Name,
		Category:           db.WhatsappMessageCategory(category),
		LanguageCode:       req.LanguageCode,
		BodyText:           req.BodyText,
		Variables:          string(vars),
		MetaApprovalStatus: status,
		DisplayName:        req.DisplayName,
		Description:        req.Description,
		HeaderText:         pgconv.ParseStringPtrToPgText(req.HeaderText),
		HeaderVariable:     pgconv.ParseStringPtrToPgText(req.HeaderVariable),
		FooterText:         pgconv.ParseStringPtrToPgText(req.FooterText),
		AllowedTriggers:    triggersToStrings(req.AllowedTriggers),
		MetaTemplateID:     pgconv.ParseStringToPgText(created.ID),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.TemplateResponse{}, ErrTemplateExists
		}
		log.Error().Err(err).Str("meta_template_id", created.ID).Msg("Template criado na Meta mas não salvo no banco")
		return domain.TemplateResponse{}, err
	}
	return toTemplate(row), nil
}

// UpdatePlatformTemplate edita nome de exibição, descrição e finalidades.
func (s *Service) UpdatePlatformTemplate(ctx context.Context, id uuid.UUID, req domain.UpdatePlatformTemplateRequest) (domain.TemplateResponse, error) {
	current, err := s.repo.GetPlatformTemplate(ctx, pgconv.ParseUUIDToPgType(id))
	if err != nil {
		return domain.TemplateResponse{}, notFound(err, ErrTemplateNotFound)
	}
	tpl := toTemplate(current)
	if err := domain.ValidateTriggers(req.AllowedTriggers, tpl.AllVariables()); err != nil {
		return domain.TemplateResponse{}, err
	}
	if err := domain.ValidateBillingLayout(req.AllowedTriggers, tpl.HeaderVariable, tpl.Variables); err != nil {
		return domain.TemplateResponse{}, err
	}

	display := strings.TrimSpace(req.DisplayName)
	if display == "" {
		display = tpl.Name
	}
	row, err := s.repo.UpdatePlatformTemplateInfo(ctx, db.UpdatePlatformTemplateInfoParams{
		ID:              current.ID,
		DisplayName:     display,
		Description:     strings.TrimSpace(req.Description),
		AllowedTriggers: triggersToStrings(req.AllowedTriggers),
	})
	if err != nil {
		return domain.TemplateResponse{}, notFound(err, ErrTemplateNotFound)
	}
	return toTemplate(row), nil
}

func (s *Service) SetPlatformTemplateActive(ctx context.Context, id uuid.UUID, active bool) (domain.TemplateResponse, error) {
	row, err := s.repo.SetPlatformTemplateActive(ctx, db.SetPlatformTemplateActiveParams{
		ID:       pgconv.ParseUUIDToPgType(id),
		IsActive: active,
	})
	if err != nil {
		return domain.TemplateResponse{}, notFound(err, ErrTemplateNotFound)
	}
	return toTemplate(row), nil
}

// SyncPlatformTemplate busca o status atual na Meta.
func (s *Service) SyncPlatformTemplate(ctx context.Context, id uuid.UUID) (domain.TemplateResponse, error) {
	current, err := s.repo.GetPlatformTemplate(ctx, pgconv.ParseUUIDToPgType(id))
	if err != nil {
		return domain.TemplateResponse{}, notFound(err, ErrTemplateNotFound)
	}
	if !current.MetaTemplateID.Valid || current.MetaTemplateID.String == "" {
		return domain.TemplateResponse{}, ErrNoMetaTemplateID
	}
	if s.accessToken == "" {
		return domain.TemplateResponse{}, ErrMetaNotConfigured
	}

	remote, err := s.meta.GetTemplate(ctx, current.MetaTemplateID.String, s.accessToken)
	if err != nil {
		return domain.TemplateResponse{}, fmt.Errorf("%w: %v", ErrMetaRequest, err)
	}
	row, err := s.applyMetaStatus(ctx, current.ID, remote.Status, remote.RejectionReason, remote.Category)
	if err != nil {
		return domain.TemplateResponse{}, err
	}
	return toTemplate(row), nil
}

func (s *Service) applyMetaStatus(ctx context.Context, id pgtype.UUID, status, reason, category string) (db.WhatsappTemplate, error) {
	cat := db.NullWhatsappMessageCategory{}
	if category == domain.CategoryMarketing || category == domain.CategoryUtility || category == "authentication" {
		cat = db.NullWhatsappMessageCategory{WhatsappMessageCategory: db.WhatsappMessageCategory(category), Valid: true}
	}
	return s.repo.UpdateTemplateMetaStatus(ctx, db.UpdateTemplateMetaStatusParams{
		ID:                 id,
		MetaApprovalStatus: strings.ToLower(status),
		RejectionReason:    pgconv.ParseStringToPgText(reason),
		Category:           cat,
	})
}

// HandleTemplateStatusUpdate aplica o webhook message_template_status_update.
func (s *Service) HandleTemplateStatusUpdate(ctx context.Context, metaTemplateID, event, reason string) error {
	current, err := s.repo.GetTemplateByMetaID(ctx, pgconv.ParseStringToPgText(metaTemplateID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // template criado fora da ProTrack
	}
	if err != nil {
		return err
	}
	if strings.EqualFold(reason, "NONE") {
		reason = ""
	}
	_, err = s.applyMetaStatus(ctx, current.ID, event, reason, "")
	return err
}

// HandleTemplateCategoryUpdate aplica o webhook template_category_update.
func (s *Service) HandleTemplateCategoryUpdate(ctx context.Context, metaTemplateID, newCategory string) error {
	current, err := s.repo.GetTemplateByMetaID(ctx, pgconv.ParseStringToPgText(metaTemplateID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = s.applyMetaStatus(ctx, current.ID, current.MetaApprovalStatus, pgconv.ParsePgTextToString(current.RejectionReason), strings.ToLower(newCategory))
	return err
}

// ---------------------------------------------------------------------------
// Automações da empresa
// ---------------------------------------------------------------------------

// companyMode devolve o modo de WhatsApp da empresa (sem configuração = conta da ProTrack).
func (s *Service) companyMode(ctx context.Context, companyID uuid.UUID) (metaDomain.WhatsAppMode, error) {
	cfg, err := s.repo.GetCompanyWhatsAppConfig(ctx, pgconv.ParseUUIDToPgType(companyID))
	if errors.Is(err, pgx.ErrNoRows) {
		return metaDomain.WhatsAppModePlatformShared, nil
	}
	if err != nil {
		return "", err
	}
	return metaDomain.WhatsAppMode(cfg.Mode), nil
}

// usableBy diz se o template pertence à conta que a empresa usa para enviar.
// Na conta da ProTrack só o catálogo; na conta própria só os templates dela
// (o catálogo não existe no WABA da empresa).
func usableBy(t domain.TemplateResponse, companyID uuid.UUID, mode metaDomain.WhatsAppMode) bool {
	if !t.IsActive || t.Status != domain.StatusApproved {
		return false
	}
	if mode == metaDomain.WhatsAppModeOwnWABA {
		return t.CompanyID != nil && *t.CompanyID == companyID
	}
	return t.CompanyID == nil
}

// ListTriggerOptions devolve cada gatilho com os templates compatíveis e a automação atual.
func (s *Service) ListTriggerOptions(ctx context.Context, companyID uuid.UUID) ([]domain.TriggerOption, error) {
	mode, err := s.companyMode(ctx, companyID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListUsableTemplatesForCompany(ctx, pgconv.ParseUUIDToPgType(companyID))
	if err != nil {
		return nil, err
	}
	autos, err := s.repo.ListCompanyAutomations(ctx, pgconv.ParseUUIDToPgType(companyID))
	if err != nil {
		return nil, err
	}
	byTrigger := map[domain.Trigger]domain.AutomationResponse{}
	for _, a := range autos {
		ar := toAutomation(a)
		byTrigger[ar.Trigger] = ar
	}

	// Só os gatilhos de automação: cobrança e lembrete ficam na aba WhatsApp.
	out := make([]domain.TriggerOption, 0, len(domain.SupportedTriggers))
	for _, tr := range domain.SupportedTriggers {
		opt := domain.TriggerOption{
			Trigger:   tr,
			Label:     tr.Label(),
			Supported: slices.Contains(domain.SupportedTriggers, tr),
			Variables: domain.VariablesFor(tr),
			Templates: []domain.TemplateResponse{},
		}
		for _, r := range rows {
			t := toTemplate(r)
			if usableBy(t, companyID, mode) && t.CompatibleWith(tr) {
				opt.Templates = append(opt.Templates, t)
			}
		}
		if a, ok := byTrigger[tr]; ok {
			opt.Automation = &a
		}
		out = append(out, opt)
	}
	return out, nil
}

// checkTemplate carrega o template e confere se a empresa pode usá-lo no gatilho.
func (s *Service) checkTemplate(ctx context.Context, companyID uuid.UUID, templateID uuid.UUID, trigger domain.Trigger) (domain.TemplateResponse, error) {
	mode, err := s.companyMode(ctx, companyID)
	if err != nil {
		return domain.TemplateResponse{}, err
	}
	row, err := s.repo.GetTemplateByID(ctx, pgconv.ParseUUIDToPgType(templateID))
	if err != nil {
		return domain.TemplateResponse{}, notFound(err, ErrTemplateNotFound)
	}
	tpl := toTemplate(row)
	if !usableBy(tpl, companyID, mode) || !tpl.CompatibleWith(trigger) {
		if mode == metaDomain.WhatsAppModeOwnWABA && tpl.CompanyID == nil {
			return domain.TemplateResponse{}, ErrOwnWABANoTemplates
		}
		return domain.TemplateResponse{}, ErrTemplateNotUsable
	}
	return tpl, nil
}

func parseTrigger(raw string) (domain.Trigger, error) {
	t := domain.Trigger(raw)
	if !t.Valid() {
		return "", ErrInvalidTrigger
	}
	return t, nil
}

// UpsertAutomation cria ou atualiza a automação de um gatilho.
func (s *Service) UpsertAutomation(ctx context.Context, companyID, userID uuid.UUID, rawTrigger string, req domain.UpsertAutomationRequest) (domain.AutomationResponse, error) {
	trigger, err := parseTrigger(rawTrigger)
	if err != nil {
		return domain.AutomationResponse{}, err
	}
	if !slices.Contains(domain.SupportedTriggers, trigger) {
		return domain.AutomationResponse{}, domain.ErrTriggerNotSupported
	}
	tpl, err := s.checkTemplate(ctx, companyID, req.TemplateID, trigger)
	if err != nil {
		return domain.AutomationResponse{}, err
	}
	if err := req.Validate(tpl); err != nil {
		return domain.AutomationResponse{}, err
	}

	values, _ := json.Marshal(req.StaticValues)
	row, err := s.repo.UpsertCompanyAutomation(ctx, db.UpsertCompanyAutomationParams{
		CompanyID:    pgconv.ParseUUIDToPgType(companyID),
		TriggerType:  string(trigger),
		TemplateID:   pgconv.ParseUUIDToPgType(tpl.ID),
		StaticValues: string(values),
		SendHour:     int16(req.SendHour),
		DaysOffset:   int16(req.DaysOffset),
		IsActive:     req.IsActive,
		CreatedBy:    pgconv.OptionalUUIDToPgType(userID),
	})
	if err != nil {
		return domain.AutomationResponse{}, err
	}
	return toAutomation(row), nil
}

// SetAutomationActive liga ou desliga; ao ligar, confere que o template ainda vale.
func (s *Service) SetAutomationActive(ctx context.Context, companyID, userID uuid.UUID, rawTrigger string, active bool) (domain.AutomationResponse, error) {
	trigger, err := parseTrigger(rawTrigger)
	if err != nil {
		return domain.AutomationResponse{}, err
	}
	current, err := s.repo.GetCompanyAutomation(ctx, db.GetCompanyAutomationParams{
		CompanyID:   pgconv.ParseUUIDToPgType(companyID),
		TriggerType: string(trigger),
	})
	if err != nil {
		return domain.AutomationResponse{}, notFound(err, ErrAutomationNotFound)
	}
	if active {
		if _, err := s.checkTemplate(ctx, companyID, pgconv.PgUUIDToUUID(current.TemplateID), trigger); err != nil {
			return domain.AutomationResponse{}, err
		}
	}
	row, err := s.repo.SetCompanyAutomationActive(ctx, db.SetCompanyAutomationActiveParams{
		CompanyID:   current.CompanyID,
		TriggerType: string(trigger),
		IsActive:    active,
		UpdatedBy:   pgconv.OptionalUUIDToPgType(userID),
	})
	if err != nil {
		return domain.AutomationResponse{}, notFound(err, ErrAutomationNotFound)
	}
	return toAutomation(row), nil
}

// BirthdayPreview mostra quantos aniversariantes do mês recebem a mensagem.
func (s *Service) BirthdayPreview(ctx context.Context, companyID uuid.UUID, month int) (domain.BirthdayPreview, error) {
	if month < 1 || month > 12 {
		month = int(s.now().Month())
	}
	row, err := s.repo.CountBirthdayCustomersInMonth(ctx, db.CountBirthdayCustomersInMonthParams{
		CompanyID: pgconv.ParseUUIDToPgType(companyID),
		Month:     int32(month),
	})
	if err != nil {
		return domain.BirthdayPreview{}, err
	}
	return domain.BirthdayPreview{
		Month:              month,
		TotalBirthdays:     row.Total,
		EligibleBirthdays:  row.Eligible,
		EstimatedCostCents: row.Eligible * marketingCostCents,
	}, nil
}

// SetCustomerOptIn registra o consentimento (ou a retirada) do cliente.
func (s *Service) SetCustomerOptIn(ctx context.Context, companyID, userID, customerID uuid.UUID, optIn bool) (domain.OptInResponse, error) {
	row, err := s.repo.SetCustomerWhatsappOptIn(ctx, db.SetCustomerWhatsappOptInParams{
		OptIn:     optIn,
		UpdatedBy: pgconv.OptionalUUIDToPgType(userID),
		ID:        pgconv.ParseUUIDToPgType(customerID),
		CompanyID: pgconv.ParseUUIDToPgType(companyID),
	})
	if err != nil {
		return domain.OptInResponse{}, notFound(err, ErrCustomerNotFound)
	}
	return domain.OptInResponse{
		CustomerID: pgconv.PgUUIDToUUID(row.ID),
		OptIn:      row.WhatsappMarketingOptIn,
		OptInAt:    pgconv.PgTimestamptzToTimePtr(row.WhatsappOptInAt),
		OptOutAt:   pgconv.PgTimestamptzToTimePtr(row.WhatsappOptOutAt),
	}, nil
}

// ---------------------------------------------------------------------------
// Job e consumo da fila
// ---------------------------------------------------------------------------

// RunResult resume uma execução do job.
type RunResult struct {
	Automations int
	Queued      int
	Skipped     int
}

// RunBirthdayAutomations enfileira as mensagens de aniversário do dia. Pode
// rodar quantas vezes quiser: a trava em dispatches impede repetir.
func (s *Service) RunBirthdayAutomations(ctx context.Context) (RunResult, error) {
	var res RunResult
	autos, err := s.repo.ListDueBirthdayAutomations(ctx)
	if err != nil {
		return res, err
	}

	templates := map[uuid.UUID]domain.TemplateResponse{}
	for _, a := range autos {
		res.Automations++
		companyID := pgconv.PgUUIDToUUID(a.CompanyID)
		logger := log.With().Str("company_id", companyID.String()).Str("automation_id", pgconv.PgUUIDToUUID(a.ID).String()).Logger()

		check, err := s.eligibility.Check(ctx, companyID)
		if err != nil {
			logger.Error().Err(err).Msg("Automação de aniversário: falha ao checar elegibilidade")
			continue
		}
		if !check.Allowed {
			logger.Info().Str("motivo", check.Reason).Msg("Automação de aniversário pulada")
			res.Skipped++
			continue
		}

		templateID := pgconv.PgUUIDToUUID(a.TemplateID)
		tpl, ok := templates[templateID]
		if !ok {
			tpl, err = s.checkTemplate(ctx, companyID, templateID, domain.TriggerBirthday)
			if err != nil {
				logger.Warn().Err(err).Msg("Automação de aniversário com template indisponível")
				res.Skipped++
				continue
			}
			templates[templateID] = tpl
		}

		localDate := pgconv.FromPgDate(a.LocalDate)
		month, day, feb29 := domain.BirthdayMatch(localDate)
		customers, err := s.repo.ListBirthdayCustomers(ctx, db.ListBirthdayCustomersParams{
			CompanyID:      a.CompanyID,
			Month:          int32(month),
			Day:            int32(day),
			IsFeb28NonLeap: feb29,
		})
		if err != nil {
			logger.Error().Err(err).Msg("Automação de aniversário: falha ao buscar aniversariantes")
			continue
		}

		static := map[string]string{}
		_ = json.Unmarshal([]byte(a.StaticValues), &static)

		for _, c := range customers {
			phone := domain.NormalizePhone(c.Phone)
			if phone == "" {
				res.Skipped++
				continue
			}

			dispatch, err := s.repo.CreateAutomationDispatch(ctx, db.CreateAutomationDispatchParams{
				AutomationID:   a.ID,
				CompanyID:      a.CompanyID,
				CustomerID:     c.ID,
				OccurrenceDate: a.LocalDate,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue // já enviado hoje
			}
			if err != nil {
				logger.Error().Err(err).Msg("Automação de aniversário: falha ao registrar envio")
				continue
			}

			event := events.WhatsAppAutomation{
				DispatchID:     pgconv.PgUUIDToUUID(dispatch.ID),
				CompanyID:      companyID,
				TemplateID:     templateID,
				RecipientPhone: phone,
				Values: map[string]string{
					string(domain.VarCustomerName):      strings.TrimSpace(c.FullName),
					string(domain.VarCustomerFirstName): domain.FirstName(c.FullName),
					string(domain.VarCompanyName):       a.CompanyName,
					string(domain.VarCompanyContact):    a.CompanyPhone,
					string(domain.VarCustomText):        static[string(domain.VarCustomText)],
				},
			}
			body, _ := json.Marshal(event)
			if err := s.publisher.Publish(ctx, RoutingKeyAutomation, body); err != nil {
				logger.Error().Err(err).Msg("Automação de aniversário: falha ao publicar na fila")
				s.finish(ctx, dispatch.ID, "failed", nil, "falha ao publicar na fila: "+err.Error())
				continue
			}
			res.Queued++
		}
	}
	return res, nil
}

func (s *Service) finish(ctx context.Context, dispatchID pgtype.UUID, status string, messageID *uuid.UUID, errMsg string) {
	if err := s.repo.FinishAutomationDispatch(ctx, db.FinishAutomationDispatchParams{
		ID:                dispatchID,
		Status:            status,
		WhatsappMessageID: pgconv.OptionalPtrUUIDToPgType(messageID),
		Error:             pgconv.ParseStringToPgText(errMsg),
	}); err != nil {
		log.Error().Err(err).Msg("Falha ao atualizar envio de automação")
	}
}

// ProcessDispatch envia uma mensagem de automação tirada da fila.
func (s *Service) ProcessDispatch(ctx context.Context, event events.WhatsAppAutomation) error {
	dispatchID := pgconv.ParseUUIDToPgType(event.DispatchID)

	row, err := s.repo.GetTemplateByID(ctx, pgconv.ParseUUIDToPgType(event.TemplateID))
	if err != nil {
		s.finish(ctx, dispatchID, "failed", nil, "template não encontrado")
		return notFound(err, ErrTemplateNotFound)
	}
	tpl := toTemplate(row)

	values := domain.MetaVariablesInput{}
	for k, v := range event.Values {
		values[domain.Variable(k)] = v
	}
	header, body := tpl.BuildParams(values)

	msg, err := s.sender.SendMessage(ctx, event.CompanyID, metaDomain.SendMessageRequest{
		TemplateName:    tpl.Name,
		LanguageCode:    tpl.LanguageCode,
		RecipientPhone:  event.RecipientPhone,
		Category:        metaDomain.MessageCategory(tpl.Category),
		HeaderVariables: header,
		Variables:       body,
	})
	if err != nil {
		s.finish(ctx, dispatchID, "failed", nil, err.Error())
		return err
	}

	var messageID *uuid.UUID
	if msg != nil && msg.ID != uuid.Nil {
		messageID = &msg.ID
	}
	s.finish(ctx, dispatchID, "sent", messageID, "")
	return nil
}
