// Package service reúne as operações do painel adm (protrack-adm-web) sobre
// empresas, usuários, assinaturas, admins da plataforma, avisos e auditoria
// de qualquer empresa. Só é chamado pelo grupo /platform (token do admin da
// plataforma, papel SUPER_ADMIN).
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"
	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/validate"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	companiesDomain "github.com/ProTrack-Solutions/protrack-api/internal/companies/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/config"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	plansDomain "github.com/ProTrack-Solutions/protrack-api/internal/plans/domain"
	userDomain "github.com/ProTrack-Solutions/protrack-api/internal/users/domain"
	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrCompanyNotFound      = errors.New("empresa não encontrada")
	ErrUserNotFound         = errors.New("usuário não encontrado")
	ErrSubscriptionNotFound = errors.New("a empresa não tem assinatura")
	ErrPlanNotFound         = errors.New("plano não encontrado")
	ErrAdminNotFound        = errors.New("admin da plataforma não encontrado")
	ErrAnnouncementNotFound = errors.New("aviso não encontrado")

	ErrInvalidStatus       = errors.New("status inválido: use ACTIVE ou INACTIVE")
	ErrInvalidRole         = errors.New("papel inválido: use ADMIN ou USER")
	ErrInvalidDate         = errors.New("data inválida")
	ErrDateInPast          = errors.New("a data precisa ser no futuro")
	ErrEmailInUse          = errors.New("já existe uma conta com este e-mail")
	ErrUsernameInUse       = errors.New("este nome de usuário já está em uso")
	ErrDocumentInUse       = errors.New("já existe uma empresa com este CNPJ/CPF")
	ErrInvalidEmail        = errors.New("e-mail inválido")
	ErrLastCompanyAdmin    = errors.New("a empresa ficaria sem nenhum administrador ativo")
	ErrSelfAdmin           = errors.New("você não pode desativar a si mesmo")
	ErrLastPlatformAdmin   = errors.New("não é possível desativar o último admin ativo")
	ErrActiveStripeBilling = errors.New("a empresa tem cobrança ativa no Stripe: cancele a assinatura antes de remover")
	ErrSubscriptionEnded   = errors.New("a assinatura já está cancelada")
	ErrInvalidAnnouncement = errors.New("tipo de aviso inválido: use info, warning, success ou maintenance")
	ErrRequired            = errors.New("campos obrigatórios faltando")
)

// PasswordResetter envia o e-mail de redefinição de senha (fluxo "esqueci a senha").
type PasswordResetter interface {
	RequestPasswordReset(ctx context.Context, email string) error
}

type PlansService interface {
	GetPlanByID(ctx context.Context, planId uuid.UUID) (plansDomain.PlanResponse, error)
}

type CompaniesService interface {
	CreateCompanyTx(ctx context.Context, tx db.DBTX, req companiesDomain.CreateCompanyParams) (uuid.UUID, error)
}

type UsersService interface {
	CreateUserTx(ctx context.Context, tx db.DBTX, companyId uuid.UUID, req userDomain.CreateUserParams) (uuid.UUID, error)
}

type CompanySettingsService interface {
	SetDefaultSettings(ctx context.Context, tx db.DBTX, companyId uuid.UUID) error
}

type Service struct {
	pool      *pgxpool.Pool
	q         *db.Queries
	cfg       *config.Config
	blacklist *cache.TokenBlacklist
	plans     PlansService
	companies CompaniesService
	users     UsersService
	settings  CompanySettingsService
	resetter  PasswordResetter
	billing   Billing
}

type Deps struct {
	Pool      *pgxpool.Pool
	Cfg       *config.Config
	Blacklist *cache.TokenBlacklist
	Plans     PlansService
	Companies CompaniesService
	Users     UsersService
	Settings  CompanySettingsService
	Resetter  PasswordResetter
	Billing   Billing
}

func NewService(d Deps) *Service {
	billing := d.Billing
	if billing == nil {
		billing = StripeBilling{}
	}
	return &Service{
		pool:      d.Pool,
		q:         db.New(d.Pool),
		cfg:       d.Cfg,
		blacklist: d.Blacklist,
		plans:     d.Plans,
		companies: d.Companies,
		users:     d.Users,
		settings:  d.Settings,
		resetter:  d.Resetter,
		billing:   billing,
	}
}

// ---------------------------------------------------------------------------
// Respostas (espelham src/lib/api/types.ts do protrack-adm-web)
// ---------------------------------------------------------------------------

type Company struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	TradeName           string `json:"trade_name"`
	Document            string `json:"document"`
	DocumentType        string `json:"document_type"`
	Email               string `json:"email"`
	Phone               string `json:"phone"`
	Website             string `json:"website"`
	AddressStreet       string `json:"address_street"`
	AddressNumber       string `json:"address_number"`
	AddressComplement   string `json:"address_complement"`
	AddressNeighborhood string `json:"address_neighborhood"`
	AddressCity         string `json:"address_city"`
	AddressState        string `json:"address_state"`
	AddressZipcode      string `json:"address_zipcode"`
	AddressCountry      string `json:"address_country"`
	Status              string `json:"status"`
	Timezone            string `json:"timezone"`
	ExternalCompanyID   string `json:"external_company_id"`
	CreatedBy           string `json:"created_by"`
	UpdatedBy           string `json:"updated_by"`
	DeletedBy           string `json:"deleted_by"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
	DeletedAt           string `json:"deleted_at"`
}

type User struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Email          string `json:"email"`
	Username       string `json:"username"`
	Role           string `json:"role"`
	Status         string `json:"status"`
	CompanyID      string `json:"company_id"`
	DepartmentID   string `json:"department_id"`
	LastLoginAt    string `json:"last_login_at"`
	CreatedBy      string `json:"created_by"`
	UpdatedBy      string `json:"updated_by"`
	DeletedBy      string `json:"deleted_by"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	DeletedAt      string `json:"deleted_at"`
	DepartmentName string `json:"department_name"`
	CompanyName    string `json:"company_name"`
}

type Subscription struct {
	ID                     string `json:"id"`
	CompanyID              string `json:"company_id"`
	PlanID                 string `json:"plan_id"`
	PaymentMethodID        string `json:"payment_method_id"`
	ExternalSubscriptionID string `json:"external_subscription_id"`
	Status                 string `json:"status"`
	CurrentPeriodStart     string `json:"current_period_start"`
	CurrentPeriodEnd       string `json:"current_period_end"`
	CanceledAt             string `json:"canceled_at"`
	CreatedAt              string `json:"created_at"`
	UpdatedAt              string `json:"updated_at"`
}

type SubscriptionDetails struct {
	Subscription
	CompanyName      string `json:"company_name"`
	CompanyTradeName string `json:"company_trade_name"`
	CompanyDocument  string `json:"company_document"`
	PlanName         string `json:"plan_name"`
	PlanPriceCents   int32  `json:"plan_price_cents"`
	PlanBillingCycle string `json:"plan_billing_cycle"`
}

type UsageLimit struct {
	Used  int64  `json:"used"`
	Limit *int64 `json:"limit"`
}

type CompanyUsage struct {
	Users            UsageLimit `json:"users"`
	Products         UsageLimit `json:"products"`
	WhatsappMessages UsageLimit `json:"whatsapp_messages"`
	Customers        int64      `json:"customers"`
	SalesMonth       int64      `json:"sales_month"`
	SalesMonthAmount float64    `json:"sales_month_amount"`
	LastSaleAt       *string    `json:"last_sale_at"`
	PeriodStart      string     `json:"period_start"`
	PeriodEnd        string     `json:"period_end"`
	MonthStart       string     `json:"month_start"`
}

type Invoice struct {
	ID                string  `json:"id"`
	ExternalPaymentID string  `json:"external_payment_id"`
	AmountCents       int32   `json:"amount_cents"`
	Status            string  `json:"status"`
	PaidAt            *string `json:"paid_at"`
	CreatedAt         string  `json:"created_at"`
}

type PlatformAdmin struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type Announcement struct {
	ID          string  `json:"id"`
	CompanyID   *string `json:"company_id"`
	CompanyName string  `json:"company_name"`
	Title       string  `json:"title"`
	Content     string  `json:"content"`
	Type        string  `json:"type"`
	IsActive    bool    `json:"is_active"`
	StartsAt    string  `json:"starts_at"`
	ExpiresAt   *string `json:"expires_at"`
	CreatedAt   string  `json:"created_at"`
}

type AuditEntry struct {
	ID         string  `json:"id"`
	ActorID    string  `json:"actor_id"`
	ActorName  string  `json:"actor_name"`
	ActorEmail string  `json:"actor_email"`
	Action     string  `json:"action"`
	Path       string  `json:"path"`
	TargetID   *string `json:"target_id"`
	Payload    *string `json:"payload"`
	StatusCode int32   `json:"status_code"`
	IP         string  `json:"ip"`
	CreatedAt  string  `json:"created_at"`
}

// ---------------------------------------------------------------------------
// Requisições
// ---------------------------------------------------------------------------

type ListParams struct {
	Search   string
	Status   string
	PlanID   string // id do plano ou "none" (sem assinatura); só em empresas
	Company  string // só em usuários
	Page     int
	PerPage  int
	Paginate bool // false = devolve tudo (até 1000)
}

type UpdateCompanyRequest struct {
	Name                *string `json:"name"`
	TradeName           *string `json:"trade_name"`
	Document            *string `json:"document"`
	Email               *string `json:"email"`
	Phone               *string `json:"phone"`
	Website             *string `json:"website"`
	AddressStreet       *string `json:"address_street"`
	AddressNumber       *string `json:"address_number"`
	AddressComplement   *string `json:"address_complement"`
	AddressNeighborhood *string `json:"address_neighborhood"`
	AddressCity         *string `json:"address_city"`
	AddressState        *string `json:"address_state"`
	AddressZipcode      *string `json:"address_zipcode"`
	AddressCountry      *string `json:"address_country"`
	Timezone            *string `json:"timezone"`
}

type CreateCompanyRequest struct {
	Company struct {
		Name         string `json:"name"`
		TradeName    string `json:"trade_name"`
		Document     string `json:"document"`
		Email        string `json:"email"`
		Phone        string `json:"phone"`
		AddressCity  string `json:"address_city"`
		AddressState string `json:"address_state"`
	} `json:"company"`
	User struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"user"`
	PlanID    string `json:"plan_id"`
	PeriodEnd string `json:"period_end"`
}

type UpdateUserRequest struct {
	Name     *string `json:"name"`
	Email    *string `json:"email"`
	Username *string `json:"username"`
}

type CreateAdminRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type CreateAnnouncementRequest struct {
	CompanyID string `json:"company_id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Type      string `json:"type"`
	StartsAt  string `json:"starts_at"`
	ExpiresAt string `json:"expires_at"`
}

type AuditFilter struct {
	TargetID string
	ActorID  string
	Before   string
	Limit    int
}

// ---------------------------------------------------------------------------
// Conversões
// ---------------------------------------------------------------------------

func uuidStr(v pgtype.UUID) string {
	if !v.Valid {
		return ""
	}
	return uuid.UUID(v.Bytes).String()
}

func uuidPtr(v pgtype.UUID) *string {
	if !v.Valid {
		return nil
	}
	s := uuid.UUID(v.Bytes).String()
	return &s
}

func text(v pgtype.Text) string {
	if !v.Valid {
		return ""
	}
	return v.String
}

func ts(v pgtype.Timestamptz) string {
	if !v.Valid {
		return ""
	}
	return v.Time.UTC().Format(time.RFC3339)
}

func tsPtr(v pgtype.Timestamptz) *string {
	if !v.Valid {
		return nil
	}
	s := v.Time.UTC().Format(time.RFC3339)
	return &s
}

func pgUUID(id uuid.UUID) pgtype.UUID { return pgconv.ParseUUIDToPgType(id) }

func optText(s string) pgtype.Text {
	s = strings.TrimSpace(s)
	return pgtype.Text{String: s, Valid: s != ""}
}

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// parseDate aceita RFC 3339 ou só a data (AAAA-MM-DD, vira o fim do dia em Brasília).
func parseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		loc, lerr := time.LoadLocation("America/Sao_Paulo")
		if lerr != nil {
			loc = time.FixedZone("BRT", -3*60*60)
		}
		return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, loc), nil
	}
	return time.Time{}, ErrInvalidDate
}

func normalizeStatus(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s != "ACTIVE" && s != "INACTIVE" {
		return "", ErrInvalidStatus
	}
	return s, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func pageBounds(p ListParams) (limit, offset int32, page, perPage int) {
	page, perPage = p.Page, p.PerPage
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	if !p.Paginate {
		return 1000, 0, 1, 1000
	}
	return int32(perPage), int32((page - 1) * perPage), page, perPage
}

// revokeSessions derruba as sessões do usuário no web e no app.
func (s *Service) revokeSessions(ctx context.Context, userIDs ...pgtype.UUID) error {
	for _, id := range userIDs {
		if err := s.blacklist.RevokeUserSessions(ctx, uuidStr(id), jwt.AudienceWeb, jwt.AudienceApp); err != nil {
			return fmt.Errorf("derrubando sessões: %w", err)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Empresas
// ---------------------------------------------------------------------------

func companyFromRow(r db.PlatformGetCompanyRow) Company {
	return Company{
		ID: uuidStr(r.ID), Name: r.Name, TradeName: text(r.TradeName), Document: text(r.Document),
		DocumentType: text(r.DocumentType), Email: text(r.Email), Phone: text(r.Phone), Website: text(r.Website),
		AddressStreet: text(r.AddressStreet), AddressNumber: text(r.AddressNumber),
		AddressComplement: text(r.AddressComplement), AddressNeighborhood: text(r.AddressNeighborhood),
		AddressCity: text(r.AddressCity), AddressState: text(r.AddressState),
		AddressZipcode: text(r.AddressZipcode), AddressCountry: text(r.AddressCountry),
		Status: r.Status, Timezone: text(r.Timezone), ExternalCompanyID: r.ExternalCompanyID,
		CreatedBy: uuidStr(r.CreatedBy), UpdatedBy: uuidStr(r.UpdatedBy), DeletedBy: uuidStr(r.DeletedBy),
		CreatedAt: ts(r.CreatedAt), UpdatedAt: ts(r.UpdatedAt), DeletedAt: ts(r.DeletedAt),
	}
}

func (s *Service) ListCompanies(ctx context.Context, p ListParams) ([]Company, int64, int, int, error) {
	limit, offset, page, perPage := pageBounds(p)
	arg := db.PlatformListCompaniesParams{
		Search:    optText(p.Search),
		Status:    optText(strings.ToUpper(p.Status)),
		RowLimit:  limit,
		RowOffset: offset,
	}
	switch strings.TrimSpace(p.PlanID) {
	case "":
	case "none":
		arg.NoSubscription = true
	default:
		id, err := uuid.Parse(p.PlanID)
		if err != nil {
			return nil, 0, 0, 0, ErrPlanNotFound
		}
		arg.PlanID = pgUUID(id)
	}

	rows, err := s.q.PlatformListCompanies(ctx, arg)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	out := make([]Company, 0, len(rows))
	var total int64
	for _, r := range rows {
		total = r.TotalCount
		out = append(out, companyFromRow(db.PlatformGetCompanyRow{
			ID: r.ID, Name: r.Name, TradeName: r.TradeName, Document: r.Document, DocumentType: r.DocumentType,
			Email: r.Email, Phone: r.Phone, Website: r.Website, AddressStreet: r.AddressStreet,
			AddressNumber: r.AddressNumber, AddressComplement: r.AddressComplement,
			AddressNeighborhood: r.AddressNeighborhood, AddressCity: r.AddressCity, AddressState: r.AddressState,
			AddressZipcode: r.AddressZipcode, AddressCountry: r.AddressCountry, Status: r.Status,
			Timezone: r.Timezone, ExternalCompanyID: r.ExternalCompanyID, CreatedBy: r.CreatedBy,
			UpdatedBy: r.UpdatedBy, DeletedBy: r.DeletedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			DeletedAt: r.DeletedAt,
		}))
	}
	if len(rows) == 0 && offset > 0 {
		// Página além do fim: o total ainda precisa vir certo
		if all, err := s.q.PlatformListCompanies(ctx, db.PlatformListCompaniesParams{
			Search: arg.Search, Status: arg.Status, PlanID: arg.PlanID, NoSubscription: arg.NoSubscription,
			RowLimit: 1, RowOffset: 0,
		}); err == nil && len(all) > 0 {
			total = all[0].TotalCount
		}
	}
	return out, total, page, perPage, nil
}

func (s *Service) GetCompany(ctx context.Context, id uuid.UUID) (Company, error) {
	r, err := s.q.PlatformGetCompany(ctx, pgUUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Company{}, ErrCompanyNotFound
	}
	if err != nil {
		return Company{}, err
	}
	return companyFromRow(r), nil
}

func (s *Service) CountCompanies(ctx context.Context) (int64, error) {
	return s.q.PlatformCountCompanies(ctx)
}

func pick(v *string, current pgtype.Text, fn func(string) string) pgtype.Text {
	if v == nil {
		return current
	}
	val := strings.TrimSpace(*v)
	if fn != nil {
		val = fn(val)
	}
	return pgtype.Text{String: val, Valid: val != ""}
}

func (s *Service) UpdateCompany(ctx context.Context, id uuid.UUID, req UpdateCompanyRequest) (Company, error) {
	cur, err := s.q.PlatformGetCompany(ctx, pgUUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Company{}, ErrCompanyNotFound
	}
	if err != nil {
		return Company{}, err
	}

	name := cur.Name
	if req.Name != nil {
		name = normalize.Text(*req.Name)
		if name == "" {
			return Company{}, fmt.Errorf("%w: razão social", ErrRequired)
		}
	}

	document, docType := cur.Document, cur.DocumentType
	if req.Document != nil {
		d := normalize.Document(*req.Document)
		if d != text(cur.Document) {
			kind, err := validate.ValidateDocument(d)
			if err != nil {
				return Company{}, err
			}
			document, docType = optText(d), optText(kind)
		}
	}

	email := cur.Email
	if req.Email != nil {
		e := normalize.Email(*req.Email)
		if e != "" && !validate.IsValidEmail(e) {
			return Company{}, ErrInvalidEmail
		}
		email = optText(e)
	}

	_, err = s.q.PlatformUpdateCompany(ctx, db.PlatformUpdateCompanyParams{
		ID:                  cur.ID,
		Name:                name,
		TradeName:           pick(req.TradeName, cur.TradeName, normalize.Text),
		Document:            document,
		DocumentType:        docType,
		Email:               email,
		Phone:               pick(req.Phone, cur.Phone, normalize.Phone),
		Website:             pick(req.Website, cur.Website, nil),
		AddressStreet:       pick(req.AddressStreet, cur.AddressStreet, normalize.Text),
		AddressNumber:       pick(req.AddressNumber, cur.AddressNumber, nil),
		AddressComplement:   pick(req.AddressComplement, cur.AddressComplement, normalize.Text),
		AddressNeighborhood: pick(req.AddressNeighborhood, cur.AddressNeighborhood, normalize.Text),
		AddressCity:         pick(req.AddressCity, cur.AddressCity, normalize.Text),
		AddressState:        pick(req.AddressState, cur.AddressState, normalize.UF),
		AddressZipcode:      pick(req.AddressZipcode, cur.AddressZipcode, normalize.ZipCode),
		AddressCountry:      pick(req.AddressCountry, cur.AddressCountry, nil),
		Timezone:            pick(req.Timezone, cur.Timezone, nil),
	})
	if err != nil {
		if isUniqueViolation(err) {
			return Company{}, ErrDocumentInUse
		}
		return Company{}, err
	}
	return s.GetCompany(ctx, id)
}

// SetCompanyStatus ativa ou desativa a empresa. Ao desativar, derruba as
// sessões de todos os usuários dela.
func (s *Service) SetCompanyStatus(ctx context.Context, id uuid.UUID, status string) (int64, error) {
	status, err := normalizeStatus(status)
	if err != nil {
		return 0, err
	}
	n, err := s.q.PlatformSetCompanyStatus(ctx, db.PlatformSetCompanyStatusParams{ID: pgUUID(id), Status: status})
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, ErrCompanyNotFound
	}
	if status == "INACTIVE" {
		ids, err := s.q.PlatformCompanyUserIDs(ctx, pgUUID(id))
		if err != nil {
			return n, err
		}
		if err := s.revokeSessions(ctx, ids...); err != nil {
			return n, err
		}
	}
	return n, nil
}

// DeleteCompany remove (soft delete) a empresa e os usuários dela. Com cobrança
// ativa no Stripe, recusa: cancelar a assinatura é uma decisão separada.
func (s *Service) DeleteCompany(ctx context.Context, id uuid.UUID) error {
	if _, err := s.GetCompany(ctx, id); err != nil {
		return err
	}
	sub, err := s.q.PlatformGetCompanySubscription(ctx, pgUUID(id))
	hasSub := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if hasSub && isStripe(sub) && sub.Status != "canceled" && sub.Status != "incomplete_expired" {
		return ErrActiveStripeBilling
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	qtx := s.q.WithTx(tx)

	if hasSub && sub.Status != "canceled" {
		if err := qtx.PlatformCancelSubscriptionNow(ctx, sub.ID); err != nil {
			return err
		}
	}
	userIDs, err := qtx.PlatformDeleteCompanyUsers(ctx, pgUUID(id))
	if err != nil {
		return err
	}
	if _, err := qtx.PlatformDeleteCompany(ctx, pgUUID(id)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return s.revokeSessions(ctx, userIDs...)
}

func (s *Service) ListCompanyUsers(ctx context.Context, id uuid.UUID) ([]User, error) {
	if _, err := s.GetCompany(ctx, id); err != nil {
		return nil, err
	}
	users, _, _, _, err := s.ListUsers(ctx, ListParams{Company: id.String()})
	return users, err
}

// CreateCompany cria empresa + usuário ADMIN + assinatura manual (sem Stripe)
// válida até period_end, com as configurações padrão de um cadastro novo.
func (s *Service) CreateCompany(ctx context.Context, req CreateCompanyRequest) (uuid.UUID, error) {
	if strings.TrimSpace(req.Company.Name) == "" || strings.TrimSpace(req.Company.Document) == "" ||
		strings.TrimSpace(req.Company.Email) == "" || strings.TrimSpace(req.User.Name) == "" ||
		strings.TrimSpace(req.User.Email) == "" || req.User.Password == "" || req.PlanID == "" || req.PeriodEnd == "" {
		return uuid.Nil, ErrRequired
	}

	planID, err := uuid.Parse(req.PlanID)
	if err != nil {
		return uuid.Nil, ErrPlanNotFound
	}
	if _, err := s.plans.GetPlanByID(ctx, planID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, ErrPlanNotFound
		}
		return uuid.Nil, err
	}

	periodEnd, err := parseDate(req.PeriodEnd)
	if err != nil {
		return uuid.Nil, err
	}
	if !periodEnd.After(time.Now()) {
		return uuid.Nil, ErrDateInPast
	}

	userEmail := normalize.Email(req.User.Email)
	if !validate.IsValidEmail(userEmail) {
		return uuid.Nil, ErrInvalidEmail
	}
	if inUse, err := s.q.PlatformUserEmailInUse(ctx, db.PlatformUserEmailInUseParams{Email: userEmail, ID: pgUUID(uuid.Nil)}); err != nil {
		return uuid.Nil, err
	} else if inUse {
		return uuid.Nil, ErrEmailInUse
	}
	if u := strings.TrimSpace(req.User.Username); u != "" {
		if inUse, err := s.q.PlatformUsernameInUse(ctx, db.PlatformUsernameInUseParams{Username: u, ID: pgUUID(uuid.Nil)}); err != nil {
			return uuid.Nil, err
		} else if inUse {
			return uuid.Nil, ErrUsernameInUse
		}
	}
	document := normalize.Document(req.Company.Document)
	if inUse, err := s.q.PlatformCompanyDocumentInUse(ctx, optText(document)); err != nil {
		return uuid.Nil, err
	} else if inUse {
		return uuid.Nil, ErrDocumentInUse
	}

	tradeName := strings.TrimSpace(req.Company.TradeName)
	if tradeName == "" {
		tradeName = req.Company.Name
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)

	companyID, err := s.companies.CreateCompanyTx(ctx, tx, companiesDomain.CreateCompanyParams{
		Name:              req.Company.Name,
		TradeName:         tradeName,
		Document:          document,
		Email:             req.Company.Email,
		Phone:             req.Company.Phone,
		AddressCity:       req.Company.AddressCity,
		AddressState:      req.Company.AddressState,
		AddressCountry:    "BR",
		Timezone:          "America/Sao_Paulo",
		Status:            "ACTIVE",
		ExternalCompanyId: "manual",
	})
	if err != nil {
		if isUniqueViolation(err) {
			return uuid.Nil, ErrDocumentInUse
		}
		return uuid.Nil, err
	}

	if _, err := s.users.CreateUserTx(ctx, tx, companyID, userDomain.CreateUserParams{
		Name:     req.User.Name,
		Email:    userEmail,
		Username: req.User.Username,
		Password: req.User.Password,
	}); err != nil {
		if isUniqueViolation(err) {
			return uuid.Nil, ErrEmailInUse
		}
		return uuid.Nil, err
	}

	if err := s.q.WithTx(tx).PlatformCreateManualSubscription(ctx, db.PlatformCreateManualSubscriptionParams{
		CompanyID:        pgUUID(companyID),
		PlanID:           pgUUID(planID),
		CurrentPeriodEnd: pgTime(periodEnd),
	}); err != nil {
		return uuid.Nil, err
	}

	if err := s.settings.SetDefaultSettings(ctx, tx, companyID); err != nil {
		return uuid.Nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return companyID, nil
}

// ---------------------------------------------------------------------------
// Assinatura da empresa
// ---------------------------------------------------------------------------

func subscriptionFrom(s db.Subscription) Subscription {
	return Subscription{
		ID: uuidStr(s.ID), CompanyID: uuidStr(s.CompanyID), PlanID: uuidStr(s.PlanID),
		PaymentMethodID: uuidStr(s.PaymentMethodID), ExternalSubscriptionID: text(s.ExternalSubscriptionID),
		Status: s.Status, CurrentPeriodStart: ts(s.CurrentPeriodStart), CurrentPeriodEnd: ts(s.CurrentPeriodEnd),
		CanceledAt: ts(s.CanceledAt), CreatedAt: ts(s.CreatedAt), UpdatedAt: ts(s.UpdatedAt),
	}
}

// isStripe diz se a assinatura é cobrada pelo Stripe (as manuais não têm id externo).
func isStripe(s db.Subscription) bool {
	return s.ExternalSubscriptionID.Valid && strings.HasPrefix(s.ExternalSubscriptionID.String, "sub_")
}

func (s *Service) companySubscription(ctx context.Context, companyID uuid.UUID) (db.Subscription, error) {
	if _, err := s.GetCompany(ctx, companyID); err != nil {
		return db.Subscription{}, err
	}
	sub, err := s.q.PlatformGetCompanySubscription(ctx, pgUUID(companyID))
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Subscription{}, ErrSubscriptionNotFound
	}
	return sub, err
}

func (s *Service) GetCompanySubscription(ctx context.Context, companyID uuid.UUID) (Subscription, error) {
	sub, err := s.companySubscription(ctx, companyID)
	if err != nil {
		return Subscription{}, err
	}
	return subscriptionFrom(sub), nil
}

func (s *Service) ChangePlan(ctx context.Context, companyID uuid.UUID, planIDRaw string) error {
	planID, err := uuid.Parse(planIDRaw)
	if err != nil {
		return ErrPlanNotFound
	}
	plan, err := s.plans.GetPlanByID(ctx, planID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPlanNotFound
	}
	if err != nil {
		return err
	}
	sub, err := s.companySubscription(ctx, companyID)
	if err != nil {
		return err
	}
	if sub.Status == "canceled" {
		return ErrSubscriptionEnded
	}
	if isStripe(sub) {
		if err := s.billing.ChangePrice(sub.ExternalSubscriptionID.String, plan.ExternalPriceId); err != nil {
			return err
		}
	}
	return s.q.PlatformSetSubscriptionPlan(ctx, db.PlatformSetSubscriptionPlanParams{ID: sub.ID, PlanID: pgUUID(planID)})
}

func (s *Service) CancelSubscription(ctx context.Context, companyID uuid.UUID, atPeriodEnd bool) error {
	sub, err := s.companySubscription(ctx, companyID)
	if err != nil {
		return err
	}
	if sub.Status == "canceled" {
		return ErrSubscriptionEnded
	}
	if isStripe(sub) {
		if err := s.billing.Cancel(sub.ExternalSubscriptionID.String, atPeriodEnd); err != nil {
			return err
		}
	}
	if atPeriodEnd {
		return s.q.PlatformScheduleSubscriptionCancel(ctx, sub.ID)
	}
	if err := s.q.PlatformCancelSubscriptionNow(ctx, sub.ID); err != nil {
		return err
	}
	ids, err := s.q.PlatformCompanyUserIDs(ctx, pgUUID(companyID))
	if err != nil {
		return err
	}
	return s.revokeSessions(ctx, ids...)
}

// ExtendSubscription libera o acesso sem cobrança até `until`. No Stripe vira
// teste grátis até a data (a próxima cobrança acontece nela).
func (s *Service) ExtendSubscription(ctx context.Context, companyID uuid.UUID, untilRaw string) error {
	until, err := parseDate(untilRaw)
	if err != nil {
		return err
	}
	if !until.After(time.Now()) {
		return ErrDateInPast
	}
	sub, err := s.companySubscription(ctx, companyID)
	if err != nil {
		return err
	}
	if isStripe(sub) {
		if sub.Status == "canceled" {
			return ErrSubscriptionEnded
		}
		if err := s.billing.ExtendTrial(sub.ExternalSubscriptionID.String, until); err != nil {
			return err
		}
	}
	return s.q.PlatformSetSubscriptionPeriodEnd(ctx, db.PlatformSetSubscriptionPeriodEndParams{
		ID: sub.ID, CurrentPeriodEnd: pgTime(until),
	})
}

func (s *Service) ListSubscriptions(ctx context.Context) ([]SubscriptionDetails, error) {
	rows, err := s.q.PlatformListSubscriptions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SubscriptionDetails, 0, len(rows))
	for _, r := range rows {
		out = append(out, SubscriptionDetails{
			Subscription: subscriptionFrom(db.Subscription{
				ID: r.ID, CompanyID: r.CompanyID, PlanID: r.PlanID, PaymentMethodID: r.PaymentMethodID,
				ExternalSubscriptionID: r.ExternalSubscriptionID, Status: r.Status,
				CurrentPeriodStart: r.CurrentPeriodStart, CurrentPeriodEnd: r.CurrentPeriodEnd,
				CanceledAt: r.CanceledAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			}),
			CompanyName: r.CompanyName, CompanyTradeName: r.CompanyTradeName, CompanyDocument: r.CompanyDocument,
			PlanName: r.PlanName, PlanPriceCents: r.PlanPriceCents, PlanBillingCycle: r.PlanBillingCycle,
		})
	}
	return out, nil
}

func (s *Service) ListCompanyInvoices(ctx context.Context, companyID uuid.UUID) ([]Invoice, error) {
	if _, err := s.GetCompany(ctx, companyID); err != nil {
		return nil, err
	}
	rows, err := s.q.PlatformListCompanyInvoices(ctx, pgUUID(companyID))
	if err != nil {
		return nil, err
	}
	out := make([]Invoice, 0, len(rows))
	for _, r := range rows {
		out = append(out, Invoice{
			ID: uuidStr(r.ID), ExternalPaymentID: r.ExternalPaymentID, AmountCents: r.AmountCents,
			Status: r.Status, PaidAt: tsPtr(r.PaidAt), CreatedAt: ts(r.CreatedAt),
		})
	}
	return out, nil
}

// CompanyUsage compara o uso da empresa com os limites do plano. As mensagens
// de WhatsApp contam no período vigente da assinatura (mesma regra do ERP).
func (s *Service) CompanyUsage(ctx context.Context, companyID uuid.UUID) (CompanyUsage, error) {
	if _, err := s.GetCompany(ctx, companyID); err != nil {
		return CompanyUsage{}, err
	}

	now := time.Now()
	periodEnd := now
	periodStart := now.AddDate(0, -1, 0)
	var limits map[string]*int64

	sub, err := s.q.PlatformGetCompanySubscription(ctx, pgUUID(companyID))
	switch {
	case err == nil:
		if sub.CurrentPeriodEnd.Valid {
			periodEnd = sub.CurrentPeriodEnd.Time
		}
		plan, perr := s.plans.GetPlanByID(ctx, pgconv.PgUUIDToUUID(sub.PlanID))
		if perr != nil && !errors.Is(perr, pgx.ErrNoRows) {
			return CompanyUsage{}, perr
		}
		if perr == nil {
			if strings.EqualFold(plan.BillingCycle, "yearly") {
				periodStart = periodEnd.AddDate(-1, 0, 0)
			} else {
				periodStart = periodEnd.AddDate(0, -1, 0)
			}
			limits = map[string]*int64{}
			for _, f := range plan.Features {
				v := f.LimitValue
				if f.IsEnabled && v > 0 {
					limits[f.FeatureKey] = &v
				}
			}
		}
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return CompanyUsage{}, err
	}

	loc, lerr := time.LoadLocation("America/Sao_Paulo")
	if lerr != nil {
		loc = time.FixedZone("BRT", -3*60*60)
	}
	local := now.In(loc)
	monthStart := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, loc)

	r, err := s.q.PlatformCompanyUsage(ctx, db.PlatformCompanyUsageParams{
		CompanyID:   pgUUID(companyID),
		PeriodStart: pgTime(periodStart),
		PeriodEnd:   pgTime(periodEnd),
		MonthStart:  pgTime(monthStart),
	})
	if err != nil {
		return CompanyUsage{}, err
	}

	return CompanyUsage{
		Users:            UsageLimit{Used: r.Users, Limit: limits["max_users"]},
		Products:         UsageLimit{Used: r.Products, Limit: limits["max_products"]},
		WhatsappMessages: UsageLimit{Used: r.WhatsappMessages, Limit: limits["max_whatsapp_integration"]},
		Customers:        r.Customers,
		SalesMonth:       r.SalesMonth,
		SalesMonthAmount: r.SalesMonthAmount,
		LastSaleAt:       tsPtr(r.LastSaleAt),
		PeriodStart:      periodStart.UTC().Format(time.RFC3339),
		PeriodEnd:        periodEnd.UTC().Format(time.RFC3339),
		MonthStart:       monthStart.UTC().Format(time.RFC3339),
	}, nil
}

// ---------------------------------------------------------------------------
// Usuários
// ---------------------------------------------------------------------------

func userFromRow(r db.PlatformGetUserRow) User {
	return User{
		ID: uuidStr(r.ID), Name: r.Name, Email: r.Email, Username: text(r.Username), Role: r.Role,
		Status: r.Status, CompanyID: uuidStr(r.CompanyID), DepartmentID: uuidStr(r.DepartmentID),
		LastLoginAt: ts(r.LastLoginAt), CreatedBy: uuidStr(r.CreatedBy), UpdatedBy: uuidStr(r.UpdatedBy),
		DeletedBy: uuidStr(r.DeletedBy), CreatedAt: ts(r.CreatedAt), UpdatedAt: ts(r.UpdatedAt),
		DeletedAt: ts(r.DeletedAt), DepartmentName: r.DepartmentName, CompanyName: r.CompanyName,
	}
}

func (s *Service) ListUsers(ctx context.Context, p ListParams) ([]User, int64, int, int, error) {
	limit, offset, page, perPage := pageBounds(p)
	arg := db.PlatformListUsersParams{
		Search:    optText(p.Search),
		Status:    optText(strings.ToUpper(p.Status)),
		RowLimit:  limit,
		RowOffset: offset,
	}
	if p.Company != "" {
		id, err := uuid.Parse(p.Company)
		if err != nil {
			return nil, 0, 0, 0, ErrCompanyNotFound
		}
		arg.CompanyID = pgUUID(id)
	}
	rows, err := s.q.PlatformListUsers(ctx, arg)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	out := make([]User, 0, len(rows))
	var total int64
	for _, r := range rows {
		total = r.TotalCount
		out = append(out, userFromRow(db.PlatformGetUserRow{
			ID: r.ID, Name: r.Name, Email: r.Email, Username: r.Username, Role: r.Role, Status: r.Status,
			CompanyID: r.CompanyID, DepartmentID: r.DepartmentID, LastLoginAt: r.LastLoginAt,
			CreatedBy: r.CreatedBy, UpdatedBy: r.UpdatedBy, DeletedBy: r.DeletedBy, CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt, DeletedAt: r.DeletedAt, DepartmentName: r.DepartmentName,
			CompanyName: r.CompanyName,
		}))
	}
	if len(rows) == 0 && offset > 0 {
		arg.RowLimit, arg.RowOffset = 1, 0
		if all, err := s.q.PlatformListUsers(ctx, arg); err == nil && len(all) > 0 {
			total = all[0].TotalCount
		}
	}
	return out, total, page, perPage, nil
}

func (s *Service) CountUsers(ctx context.Context) (int64, error) {
	return s.q.PlatformCountUsers(ctx)
}

func (s *Service) getUserRow(ctx context.Context, id uuid.UUID) (db.PlatformGetUserRow, error) {
	r, err := s.q.PlatformGetUser(ctx, pgUUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrUserNotFound
	}
	return r, err
}

func (s *Service) GetUser(ctx context.Context, id uuid.UUID) (User, error) {
	r, err := s.getUserRow(ctx, id)
	if err != nil {
		return User{}, err
	}
	return userFromRow(r), nil
}

// UpdateUser grava nome, e-mail e usuário. Status e papel têm rotas próprias.
func (s *Service) UpdateUser(ctx context.Context, id uuid.UUID, req UpdateUserRequest) (User, error) {
	cur, err := s.getUserRow(ctx, id)
	if err != nil {
		return User{}, err
	}

	name := cur.Name
	if req.Name != nil {
		name = normalize.Text(*req.Name)
		if name == "" {
			return User{}, fmt.Errorf("%w: nome", ErrRequired)
		}
	}

	email := cur.Email
	if req.Email != nil {
		email = normalize.Email(*req.Email)
		if !validate.IsValidEmail(email) {
			return User{}, ErrInvalidEmail
		}
		if !strings.EqualFold(email, cur.Email) {
			inUse, err := s.q.PlatformUserEmailInUse(ctx, db.PlatformUserEmailInUseParams{Email: email, ID: cur.ID})
			if err != nil {
				return User{}, err
			}
			if inUse {
				return User{}, ErrEmailInUse
			}
		}
	}

	username := cur.Username
	if req.Username != nil {
		u := strings.TrimSpace(*req.Username)
		if u != "" && !strings.EqualFold(u, text(cur.Username)) {
			inUse, err := s.q.PlatformUsernameInUse(ctx, db.PlatformUsernameInUseParams{Username: u, ID: cur.ID})
			if err != nil {
				return User{}, err
			}
			if inUse {
				return User{}, ErrUsernameInUse
			}
		}
		username = optText(u)
	}

	if _, err := s.q.PlatformUpdateUser(ctx, db.PlatformUpdateUserParams{
		ID: cur.ID, Name: name, Email: email, Username: username,
	}); err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrEmailInUse
		}
		return User{}, err
	}

	// E-mail é o login: com ele trocado, a sessão antiga não deve continuar
	if !strings.EqualFold(email, cur.Email) {
		if err := s.revokeSessions(ctx, cur.ID); err != nil {
			return User{}, err
		}
	}
	return s.GetUser(ctx, id)
}

// ensureOtherAdmin barra a operação que deixaria a empresa sem admin ativo.
func (s *Service) ensureOtherAdmin(ctx context.Context, u db.PlatformGetUserRow) error {
	if u.Role != "ADMIN" || u.Status != "ACTIVE" || !u.CompanyID.Valid {
		return nil
	}
	n, err := s.q.PlatformCountActiveAdmins(ctx, u.CompanyID)
	if err != nil {
		return err
	}
	if n <= 1 {
		return ErrLastCompanyAdmin
	}
	return nil
}

func (s *Service) SetUserStatus(ctx context.Context, id uuid.UUID, status string) error {
	status, err := normalizeStatus(status)
	if err != nil {
		return err
	}
	u, err := s.getUserRow(ctx, id)
	if err != nil {
		return err
	}
	if status == "INACTIVE" {
		if err := s.ensureOtherAdmin(ctx, u); err != nil {
			return err
		}
	}
	if _, err := s.q.PlatformSetUserStatus(ctx, db.PlatformSetUserStatusParams{ID: u.ID, Status: status}); err != nil {
		return err
	}
	if status == "INACTIVE" {
		return s.revokeSessions(ctx, u.ID)
	}
	return nil
}

func (s *Service) SetUserRole(ctx context.Context, id uuid.UUID, role string) error {
	role = strings.ToUpper(strings.TrimSpace(role))
	if role != "ADMIN" && role != "USER" {
		return ErrInvalidRole
	}
	u, err := s.getUserRow(ctx, id)
	if err != nil {
		return err
	}
	if u.Role == role {
		return nil
	}
	if role == "USER" {
		if err := s.ensureOtherAdmin(ctx, u); err != nil {
			return err
		}
	}
	if _, err := s.q.PlatformSetUserRole(ctx, db.PlatformSetUserRoleParams{ID: u.ID, Role: role}); err != nil {
		return err
	}
	// O papel vai no token: o próximo login já sai com o novo
	return s.revokeSessions(ctx, u.ID)
}

func (s *Service) DeleteUser(ctx context.Context, id uuid.UUID) error {
	u, err := s.getUserRow(ctx, id)
	if err != nil {
		return err
	}
	if err := s.ensureOtherAdmin(ctx, u); err != nil {
		return err
	}
	if _, err := s.q.PlatformDeleteUser(ctx, u.ID); err != nil {
		return err
	}
	return s.revokeSessions(ctx, u.ID)
}

func (s *Service) RevokeUserSessions(ctx context.Context, id uuid.UUID) error {
	u, err := s.getUserRow(ctx, id)
	if err != nil {
		return err
	}
	return s.revokeSessions(ctx, u.ID)
}

// SendPasswordReset envia o e-mail de redefinição (o mesmo do "esqueci a senha")
// e devolve o e-mail para onde foi.
func (s *Service) SendPasswordReset(ctx context.Context, id uuid.UUID) (string, error) {
	u, err := s.getUserRow(ctx, id)
	if err != nil {
		return "", err
	}
	if err := s.resetter.RequestPasswordReset(ctx, u.Email); err != nil {
		return "", err
	}
	return u.Email, nil
}

// ---------------------------------------------------------------------------
// Admins da plataforma
// ---------------------------------------------------------------------------

func (s *Service) ListAdmins(ctx context.Context) ([]PlatformAdmin, error) {
	rows, err := s.q.PlatformListAdmins(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PlatformAdmin, 0, len(rows))
	for _, r := range rows {
		out = append(out, PlatformAdmin{
			ID: uuidStr(r.ID), Name: r.Name, Email: r.Email, Status: r.Status,
			CreatedAt: ts(r.CreatedAt), UpdatedAt: ts(r.UpdatedAt),
		})
	}
	return out, nil
}

func (s *Service) CreateAdmin(ctx context.Context, req CreateAdminRequest) (PlatformAdmin, error) {
	name := normalize.Text(req.Name)
	email := normalize.Email(req.Email)
	if name == "" || email == "" || req.Password == "" {
		return PlatformAdmin{}, ErrRequired
	}
	if !validate.IsValidEmail(email) {
		return PlatformAdmin{}, ErrInvalidEmail
	}
	if err := validate.ValidPassword(req.Password); err != nil {
		return PlatformAdmin{}, err
	}
	inUse, err := s.q.PlatformAdminEmailInUse(ctx, email)
	if err != nil {
		return PlatformAdmin{}, err
	}
	if inUse {
		return PlatformAdmin{}, ErrEmailInUse
	}

	// Mesmo hash do login do painel (internal/platform_admins)
	hash, err := argon2id.CreateHash(req.Password+s.cfg.SuperAdiminPepper, argon2id.DefaultParams)
	if err != nil {
		return PlatformAdmin{}, err
	}
	r, err := s.q.PlatformCreateAdmin(ctx, db.PlatformCreateAdminParams{Name: name, Email: email, PasswordHash: hash})
	if err != nil {
		if isUniqueViolation(err) {
			return PlatformAdmin{}, ErrEmailInUse
		}
		return PlatformAdmin{}, err
	}
	return PlatformAdmin{
		ID: uuidStr(r.ID), Name: r.Name, Email: r.Email, Status: r.Status,
		CreatedAt: ts(r.CreatedAt), UpdatedAt: ts(r.UpdatedAt),
	}, nil
}

// SetAdminStatus ativa ou desativa um admin. Desativar derruba o acesso na hora
// (PlatformAuthMiddleware consulta a marca no Redis); não vale para si mesmo
// nem para o último admin ativo.
func (s *Service) SetAdminStatus(ctx context.Context, actorID, id uuid.UUID, status string) error {
	status, err := normalizeStatus(status)
	if err != nil {
		return err
	}
	current, err := s.q.PlatformGetAdminStatus(ctx, pgUUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAdminNotFound
	}
	if err != nil {
		return err
	}
	if status == "INACTIVE" {
		if actorID == id {
			return ErrSelfAdmin
		}
		if current == "ACTIVE" {
			n, err := s.q.PlatformCountActivePlatformAdmins(ctx)
			if err != nil {
				return err
			}
			if n <= 1 {
				return ErrLastPlatformAdmin
			}
		}
	}
	if _, err := s.q.PlatformSetAdminStatus(ctx, db.PlatformSetAdminStatusParams{ID: pgUUID(id), Status: status}); err != nil {
		return err
	}
	if status == "INACTIVE" {
		return s.blacklist.DisablePlatformAdmin(ctx, id.String())
	}
	return s.blacklist.EnablePlatformAdmin(ctx, id.String())
}

// AdminActive diz se o admin existe e está ativo (usado no refresh do painel).
func (s *Service) AdminActive(ctx context.Context, id uuid.UUID) (bool, error) {
	status, err := s.q.PlatformGetAdminStatus(ctx, pgUUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return status == "ACTIVE", nil
}

// ---------------------------------------------------------------------------
// Avisos
// ---------------------------------------------------------------------------

var announcementTypes = map[string]bool{"info": true, "warning": true, "success": true, "maintenance": true}

func (s *Service) ListAnnouncements(ctx context.Context) ([]Announcement, error) {
	rows, err := s.q.PlatformListAnnouncements(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Announcement, 0, len(rows))
	for _, r := range rows {
		out = append(out, Announcement{
			ID: uuidStr(r.ID), CompanyID: uuidPtr(r.CompanyID), CompanyName: r.CompanyName,
			Title: r.Title, Content: r.Content, Type: r.Type, IsActive: r.IsActive,
			StartsAt: ts(r.StartsAt), ExpiresAt: tsPtr(r.ExpiresAt), CreatedAt: ts(r.CreatedAt),
		})
	}
	return out, nil
}

// CreateAnnouncement publica um aviso para uma empresa ou, sem company_id, para
// todas (uma cópia por empresa, que é o que o ERP lê).
func (s *Service) CreateAnnouncement(ctx context.Context, actorID uuid.UUID, req CreateAnnouncementRequest) (uuid.UUID, error) {
	title := strings.TrimSpace(req.Title)
	content := strings.TrimSpace(req.Content)
	if title == "" || content == "" {
		return uuid.Nil, fmt.Errorf("%w: título e mensagem", ErrRequired)
	}
	kind := strings.ToLower(strings.TrimSpace(req.Type))
	if kind == "" {
		kind = "info"
	}
	if !announcementTypes[kind] {
		return uuid.Nil, ErrInvalidAnnouncement
	}

	var startsAt, expiresAt pgtype.Timestamptz
	if strings.TrimSpace(req.StartsAt) != "" {
		t, err := parseDate(req.StartsAt)
		if err != nil {
			return uuid.Nil, err
		}
		startsAt = pgTime(t)
	}
	if strings.TrimSpace(req.ExpiresAt) != "" {
		t, err := parseDate(req.ExpiresAt)
		if err != nil {
			return uuid.Nil, err
		}
		if !t.After(time.Now()) {
			return uuid.Nil, ErrDateInPast
		}
		expiresAt = pgTime(t)
	}

	if strings.TrimSpace(req.CompanyID) == "" {
		id, err := s.q.PlatformCreateAnnouncementForAll(ctx, db.PlatformCreateAnnouncementForAllParams{
			Title: title, Content: content, Type: kind, StartsAt: startsAt, ExpiresAt: expiresAt,
			CreatedBy: pgUUID(actorID),
		})
		if err != nil {
			return uuid.Nil, err
		}
		return pgconv.PgUUIDToUUID(id), nil
	}

	companyID, err := uuid.Parse(req.CompanyID)
	if err != nil {
		return uuid.Nil, ErrCompanyNotFound
	}
	if _, err := s.GetCompany(ctx, companyID); err != nil {
		return uuid.Nil, err
	}
	id, err := s.q.PlatformCreateAnnouncement(ctx, db.PlatformCreateAnnouncementParams{
		CompanyID: pgUUID(companyID), Title: title, Content: content, Type: kind,
		StartsAt: startsAt, ExpiresAt: expiresAt, CreatedBy: pgUUID(actorID),
	})
	if err != nil {
		return uuid.Nil, err
	}
	return pgconv.PgUUIDToUUID(id), nil
}

func (s *Service) DeleteAnnouncement(ctx context.Context, actorID, id uuid.UUID) error {
	n, err := s.q.PlatformDeleteAnnouncement(ctx, db.PlatformDeleteAnnouncementParams{
		ID: pgUUID(id), DeletedBy: pgUUID(actorID),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrAnnouncementNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Auditoria
// ---------------------------------------------------------------------------

type AuditRecord struct {
	ActorID    uuid.UUID
	Action     string
	Path       string
	TargetID   *uuid.UUID
	Payload    string
	StatusCode int
	IP         string
}

func (s *Service) RecordAudit(ctx context.Context, r AuditRecord) error {
	var target pgtype.UUID
	if r.TargetID != nil {
		target = pgUUID(*r.TargetID)
	}
	return s.q.PlatformInsertAuditLog(ctx, db.PlatformInsertAuditLogParams{
		ActorID:    pgUUID(r.ActorID),
		Action:     r.Action,
		Path:       r.Path,
		TargetID:   target,
		Payload:    optText(r.Payload),
		StatusCode: int32(r.StatusCode),
		Ip:         r.IP,
	})
}

func (s *Service) ListAuditLog(ctx context.Context, f AuditFilter) ([]AuditEntry, *string, error) {
	limit := f.Limit
	if limit < 1 || limit > 200 {
		limit = 50
	}
	arg := db.PlatformListAuditLogParams{RowLimit: int32(limit)}
	if f.TargetID != "" {
		id, err := uuid.Parse(f.TargetID)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: target_id", ErrInvalidDate)
		}
		arg.TargetID = pgUUID(id)
	}
	if f.ActorID != "" {
		id, err := uuid.Parse(f.ActorID)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: actor_id", ErrInvalidDate)
		}
		arg.ActorID = pgUUID(id)
	}
	if f.Before != "" {
		t, err := time.Parse(time.RFC3339Nano, f.Before)
		if err != nil {
			return nil, nil, ErrInvalidDate
		}
		arg.Before = pgTime(t)
	}

	rows, err := s.q.PlatformListAuditLog(ctx, arg)
	if err != nil {
		return nil, nil, err
	}
	out := make([]AuditEntry, 0, len(rows))
	for _, r := range rows {
		var payload *string
		if r.Payload.Valid {
			p := r.Payload.String
			payload = &p
		}
		out = append(out, AuditEntry{
			ID: uuidStr(r.ID), ActorID: uuidStr(r.ActorID), ActorName: r.ActorName, ActorEmail: r.ActorEmail,
			Action: r.Action, Path: r.Path, TargetID: uuidPtr(r.TargetID), Payload: payload,
			StatusCode: r.StatusCode, IP: r.Ip,
			CreatedAt: r.CreatedAt.Time.UTC().Format(time.RFC3339Nano),
		})
	}
	var next *string
	if len(rows) == limit {
		n := rows[len(rows)-1].CreatedAt.Time.UTC().Format(time.RFC3339Nano)
		next = &n
	}
	return out, next, nil
}
