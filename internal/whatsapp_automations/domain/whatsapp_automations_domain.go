// Package domain define o catálogo de templates de WhatsApp por finalidade e os
// disparos automáticos (aniversário, cobrança, lembrete). Plano em
// docs/whatsapp-automacoes.md.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Trigger é a condição que dispara a mensagem.
type Trigger string

const (
	TriggerBirthday    Trigger = "birthday"
	TriggerSaleOverdue Trigger = "sale_overdue"
	TriggerDueReminder Trigger = "due_reminder"
)

// Triggers em ordem de exibição.
var Triggers = []Trigger{TriggerBirthday, TriggerSaleOverdue, TriggerDueReminder}

var triggerLabels = map[Trigger]string{
	TriggerBirthday:    "Aniversário do cliente",
	TriggerSaleOverdue: "Cobrança de venda vencida",
	TriggerDueReminder: "Lembrete de vencimento",
}

func (t Trigger) Valid() bool   { return slices.Contains(Triggers, t) }
func (t Trigger) Label() string { return triggerLabels[t] }

// Variable é a chave que alimenta um {{n}} do template.
type Variable string

const (
	VarCustomerName      Variable = "customer_name"
	VarCustomerFirstName Variable = "customer_first_name"
	VarCompanyName       Variable = "company_name"
	VarCompanyContact    Variable = "company_contact"
	VarCustomText        Variable = "custom_text"
	VarAmount            Variable = "amount"
	VarDueDate           Variable = "due_date"
	VarPurchaseDate      Variable = "purchase_date"
)

// VariableInfo descreve uma chave para o painel (rótulo e exemplo enviado à Meta).
type VariableInfo struct {
	Key      Variable  `json:"key"`
	Label    string    `json:"label"`
	Example  string    `json:"example"`
	Triggers []Trigger `json:"triggers"`
}

var common = []Trigger{TriggerBirthday, TriggerSaleOverdue, TriggerDueReminder}
var billing = []Trigger{TriggerSaleOverdue, TriggerDueReminder}

// Variables é o catálogo de chaves e em quais gatilhos cada uma existe.
var Variables = []VariableInfo{
	{VarCustomerName, "Nome completo do cliente", "Maria Souza", common},
	{VarCustomerFirstName, "Primeiro nome do cliente", "Maria", common},
	{VarCompanyName, "Nome da empresa", "Loja Exemplo", common},
	{VarCompanyContact, "Contato da empresa", "(11) 99999-0000", common},
	{VarCustomText, "Texto definido pela empresa na automação", "10% de desconto", common},
	{VarAmount, "Valor (R$)", "150,00", billing},
	{VarDueDate, "Data de vencimento", "10/01/2027", billing},
	{VarPurchaseDate, "Data da compra", "10/12/2026", billing},
}

func variableInfo(v Variable) (VariableInfo, bool) {
	for _, info := range Variables {
		if info.Key == v {
			return info, true
		}
	}
	return VariableInfo{}, false
}

// Example devolve o valor de exemplo de uma chave (usado na submissão à Meta).
func (v Variable) Example() string {
	info, _ := variableInfo(v)
	return info.Example
}

// AvailableIn diz se a chave tem valor no gatilho.
func (v Variable) AvailableIn(t Trigger) bool {
	info, ok := variableInfo(v)
	return ok && slices.Contains(info.Triggers, t)
}

// VariablesFor lista as chaves disponíveis num gatilho.
func VariablesFor(t Trigger) []VariableInfo {
	var out []VariableInfo
	for _, info := range Variables {
		if slices.Contains(info.Triggers, t) {
			out = append(out, info)
		}
	}
	return out
}

// Categorias que o catálogo aceita (authentication tem formato próprio na Meta).
const (
	CategoryMarketing = "marketing"
	CategoryUtility   = "utility"
)

// Status de aprovação na Meta (guardados em minúsculas).
const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
	StatusPaused   = "paused"
	StatusDisabled = "disabled"
)

var (
	ErrInvalidName          = errors.New("nome inválido: use só letras minúsculas, números e _ (máx. 512)")
	ErrInvalidCategory      = errors.New("categoria inválida: use marketing ou utility")
	ErrInvalidLanguage      = errors.New("idioma inválido (ex.: pt_BR)")
	ErrBodyRequired         = errors.New("o corpo da mensagem é obrigatório")
	ErrBodyTooLong          = errors.New("o corpo pode ter no máximo 1024 caracteres")
	ErrHeaderTooLong        = errors.New("o cabeçalho pode ter no máximo 60 caracteres")
	ErrFooterTooLong        = errors.New("o rodapé pode ter no máximo 60 caracteres")
	ErrFooterVariable       = errors.New("o rodapé não pode ter variáveis")
	ErrPlaceholderSequence  = errors.New("as variáveis do corpo precisam ser {{1}}, {{2}}... em sequência, sem pular números")
	ErrVariablesMismatch    = errors.New("informe uma chave para cada variável do corpo")
	ErrBodyEdgeVariable     = errors.New("o corpo não pode começar nem terminar com uma variável (regra da Meta)")
	ErrHeaderPlaceholder    = errors.New("o cabeçalho aceita no máximo uma variável, {{1}}")
	ErrHeaderVariable       = errors.New("informe a chave da variável do cabeçalho (e só quando ele tiver {{1}})")
	ErrUnknownVariable      = errors.New("chave de variável desconhecida")
	ErrTriggersRequired     = errors.New("escolha pelo menos uma finalidade")
	ErrUnknownTrigger       = errors.New("finalidade desconhecida")
	ErrVariableNotInTrigger = errors.New("o template usa uma variável que não existe nessa finalidade")
	ErrInvalidSendHour      = errors.New("hora de envio inválida (0 a 23)")
	ErrInvalidDaysOffset    = errors.New("dias de antecedência inválidos (0 a 30)")
	ErrCustomTextRequired   = errors.New("o template usa um texto definido pela empresa: preencha custom_text")
	ErrCustomTextTooLong    = errors.New("custom_text pode ter no máximo 200 caracteres")
	ErrTriggerNotSupported  = errors.New("esse gatilho ainda não envia mensagens automáticas")
	ErrBillingLayout        = errors.New("templates de cobrança e lembrete seguem o formato do envio atual: cabeçalho {{1}} = nome da empresa; corpo {{1}} cliente, {{2}} data da compra, {{3}} valor, {{4}} vencimento, {{5}} contato da empresa")
)

// BillingBodyLayout é a ordem fixa das variáveis do corpo que a cobrança de venda
// vencida e o lembrete de vencimento enviam (sales_worker e receivable_reminders).
var BillingBodyLayout = []Variable{VarCustomerName, VarPurchaseDate, VarAmount, VarDueDate, VarCompanyContact}

// isBilling diz se a finalidade usa o envio atual de cobrança.
func (t Trigger) isBilling() bool { return t == TriggerSaleOverdue || t == TriggerDueReminder }

var (
	nameRe        = regexp.MustCompile(`^[a-z0-9_]{1,512}$`)
	languageRe    = regexp.MustCompile(`^[a-z]{2}(_[A-Z]{2})?$`)
	placeholderRe = regexp.MustCompile(`\{\{\s*(\d+)\s*\}\}`)
)

// Placeholders devolve os números dos {{n}} na ordem em que aparecem.
func Placeholders(text string) []int {
	var out []int
	for _, m := range placeholderRe.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.Atoi(m[1])
		out = append(out, n)
	}
	return out
}

// CreatePlatformTemplateRequest cria um template do catálogo da ProTrack e o
// envia para aprovação na Meta.
type CreatePlatformTemplateRequest struct {
	Name            string     `json:"name"`
	DisplayName     string     `json:"display_name"`
	Description     string     `json:"description"`
	Category        string     `json:"category"`
	LanguageCode    string     `json:"language_code"`
	HeaderText      *string    `json:"header_text"`
	HeaderVariable  *string    `json:"header_variable"`
	BodyText        string     `json:"body_text"`
	Variables       []Variable `json:"variables"`
	FooterText      *string    `json:"footer_text"`
	AllowedTriggers []Trigger  `json:"allowed_triggers"`
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

// Normalize limpa espaços e aplica padrões.
func (r *CreatePlatformTemplateRequest) Normalize() {
	r.Name = strings.TrimSpace(r.Name)
	r.DisplayName = strings.TrimSpace(r.DisplayName)
	r.Description = strings.TrimSpace(r.Description)
	r.Category = strings.ToLower(strings.TrimSpace(r.Category))
	r.LanguageCode = strings.TrimSpace(r.LanguageCode)
	if r.LanguageCode == "" {
		r.LanguageCode = "pt_BR"
	}
	r.HeaderText = trimPtr(r.HeaderText)
	r.HeaderVariable = trimPtr(r.HeaderVariable)
	r.FooterText = trimPtr(r.FooterText)
	r.BodyText = strings.TrimSpace(r.BodyText)
	if r.DisplayName == "" {
		r.DisplayName = r.Name
	}
}

// Validate aplica as regras da Meta e as de finalidade/variável da ProTrack.
func (r CreatePlatformTemplateRequest) Validate() error {
	if !nameRe.MatchString(r.Name) {
		return ErrInvalidName
	}
	if r.Category != CategoryMarketing && r.Category != CategoryUtility {
		return ErrInvalidCategory
	}
	if !languageRe.MatchString(r.LanguageCode) {
		return ErrInvalidLanguage
	}
	if r.BodyText == "" {
		return ErrBodyRequired
	}
	if len([]rune(r.BodyText)) > 1024 {
		return ErrBodyTooLong
	}

	// Corpo: {{1}}..{{n}} em ordem crescente, sem buracos; uma chave por número.
	maxN := 0
	seen := map[int]bool{}
	for _, n := range Placeholders(r.BodyText) {
		seen[n] = true
		if n > maxN {
			maxN = n
		}
	}
	for i := 1; i <= maxN; i++ {
		if !seen[i] {
			return ErrPlaceholderSequence
		}
	}
	if len(seen) != len(r.Variables) {
		return ErrVariablesMismatch
	}
	if placeholderRe.MatchString(r.BodyText) {
		loc := placeholderRe.FindAllStringIndex(r.BodyText, -1)
		if loc[0][0] == 0 || loc[len(loc)-1][1] == len(r.BodyText) {
			return ErrBodyEdgeVariable
		}
	}

	// Cabeçalho: no máximo {{1}}, e header_variable só quando houver.
	if r.HeaderText != nil {
		if len([]rune(*r.HeaderText)) > 60 {
			return ErrHeaderTooLong
		}
		ph := Placeholders(*r.HeaderText)
		if len(ph) > 1 || (len(ph) == 1 && ph[0] != 1) {
			return ErrHeaderPlaceholder
		}
		if (len(ph) == 1) != (r.HeaderVariable != nil) {
			return ErrHeaderVariable
		}
	} else if r.HeaderVariable != nil {
		return ErrHeaderVariable
	}

	if r.FooterText != nil {
		if len([]rune(*r.FooterText)) > 60 {
			return ErrFooterTooLong
		}
		if placeholderRe.MatchString(*r.FooterText) {
			return ErrFooterVariable
		}
	}

	vars := slices.Clone(r.Variables)
	if r.HeaderVariable != nil {
		vars = append(vars, Variable(*r.HeaderVariable))
	}
	for _, v := range vars {
		if _, ok := variableInfo(v); !ok {
			return fmt.Errorf("%w: %s", ErrUnknownVariable, v)
		}
	}

	if err := ValidateTriggers(r.AllowedTriggers, vars); err != nil {
		return err
	}
	return ValidateBillingLayout(r.AllowedTriggers, r.HeaderVariable, r.Variables)
}

// ValidateBillingLayout exige o formato fixo quando o template tem finalidade de
// cobrança ou lembrete, porque esses envios não usam o mapeamento de variáveis.
func ValidateBillingLayout(triggers []Trigger, header *string, body []Variable) error {
	if !slices.ContainsFunc(triggers, Trigger.isBilling) {
		return nil
	}
	if header == nil || Variable(*header) != VarCompanyName || !slices.Equal(body, BillingBodyLayout) {
		return ErrBillingLayout
	}
	return nil
}

// ValidateTriggers confere que cada finalidade existe e oferece todas as chaves.
func ValidateTriggers(triggers []Trigger, vars []Variable) error {
	if len(triggers) == 0 {
		return ErrTriggersRequired
	}
	for _, t := range triggers {
		if !t.Valid() {
			return fmt.Errorf("%w: %s", ErrUnknownTrigger, t)
		}
		for _, v := range vars {
			if !v.AvailableIn(t) {
				return fmt.Errorf("%w: %s em %s", ErrVariableNotInTrigger, v, t.Label())
			}
		}
	}
	return nil
}

// UpdatePlatformTemplateRequest edita só os metadados internos; o conteúdo
// aprovado pela Meta não muda (para mudar, crie outro template).
type UpdatePlatformTemplateRequest struct {
	DisplayName     string    `json:"display_name"`
	Description     string    `json:"description"`
	AllowedTriggers []Trigger `json:"allowed_triggers"`
}

// TemplateResponse é o template como o painel e o app enxergam.
type TemplateResponse struct {
	ID              uuid.UUID  `json:"id"`
	CompanyID       *uuid.UUID `json:"company_id"`
	Name            string     `json:"name"`
	DisplayName     string     `json:"display_name"`
	Description     string     `json:"description"`
	Category        string     `json:"category"`
	LanguageCode    string     `json:"language_code"`
	HeaderText      *string    `json:"header_text"`
	HeaderVariable  *string    `json:"header_variable"`
	BodyText        string     `json:"body_text"`
	Variables       []Variable `json:"variables"`
	FooterText      *string    `json:"footer_text"`
	AllowedTriggers []Trigger  `json:"allowed_triggers"`
	Status          string     `json:"status"`
	RejectionReason *string    `json:"rejection_reason"`
	MetaTemplateID  *string    `json:"meta_template_id"`
	IsActive        bool       `json:"is_active"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// AllVariables devolve as chaves do corpo e do cabeçalho.
func (t TemplateResponse) AllVariables() []Variable {
	vars := slices.Clone(t.Variables)
	if t.HeaderVariable != nil {
		vars = append(vars, Variable(*t.HeaderVariable))
	}
	return vars
}

// UsesCustomText diz se a empresa precisa preencher custom_text na automação.
func (t TemplateResponse) UsesCustomText() bool {
	return slices.Contains(t.AllVariables(), VarCustomText)
}

// CompatibleWith diz se o template pode ser usado num gatilho por uma empresa.
// Catálogo da ProTrack: precisa ter a finalidade. Template próprio (conta da
// empresa): basta que as variáveis existam no gatilho.
func (t TemplateResponse) CompatibleWith(trigger Trigger) bool {
	if t.CompanyID == nil && !slices.Contains(t.AllowedTriggers, trigger) {
		return false
	}
	for _, v := range t.AllVariables() {
		if !v.AvailableIn(trigger) {
			return false
		}
	}
	return true
}

// MetaVariablesInput agrupa os valores de cada chave para montar o envio.
type MetaVariablesInput map[Variable]string

// BuildParams devolve as variáveis posicionais ("1", "2"...) do cabeçalho e do corpo.
func (t TemplateResponse) BuildParams(values MetaVariablesInput) (header, body map[string]string) {
	if t.HeaderVariable != nil {
		header = map[string]string{"1": values[Variable(*t.HeaderVariable)]}
	}
	body = make(map[string]string, len(t.Variables))
	for i, v := range t.Variables {
		body[strconv.Itoa(i+1)] = values[v]
	}
	return header, body
}

// ---------------------------------------------------------------------------
// Automações
// ---------------------------------------------------------------------------

// UpsertAutomationRequest cria ou atualiza a automação de um gatilho.
type UpsertAutomationRequest struct {
	TemplateID   uuid.UUID         `json:"template_id"`
	StaticValues map[string]string `json:"static_values"`
	SendHour     int               `json:"send_hour"`
	DaysOffset   int               `json:"days_offset"`
	IsActive     bool              `json:"is_active"`
}

// Validate confere hora, antecedência e os valores fixos que o template pede.
func (r *UpsertAutomationRequest) Validate(tpl TemplateResponse) error {
	if r.SendHour < 0 || r.SendHour > 23 {
		return ErrInvalidSendHour
	}
	if r.DaysOffset < 0 || r.DaysOffset > 30 {
		return ErrInvalidDaysOffset
	}
	clean := map[string]string{}
	if tpl.UsesCustomText() {
		v := strings.TrimSpace(r.StaticValues[string(VarCustomText)])
		if v == "" {
			return ErrCustomTextRequired
		}
		if len([]rune(v)) > 200 {
			return ErrCustomTextTooLong
		}
		clean[string(VarCustomText)] = v
	}
	r.StaticValues = clean
	return nil
}

// AutomationResponse é a automação de um gatilho da empresa.
type AutomationResponse struct {
	ID           uuid.UUID         `json:"id"`
	Trigger      Trigger           `json:"trigger"`
	TemplateID   uuid.UUID         `json:"template_id"`
	StaticValues map[string]string `json:"static_values"`
	SendHour     int               `json:"send_hour"`
	DaysOffset   int               `json:"days_offset"`
	IsActive     bool              `json:"is_active"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// TriggerOption é um gatilho com os templates que a empresa pode escolher.
type TriggerOption struct {
	Trigger    Trigger             `json:"trigger"`
	Label      string              `json:"label"`
	Supported  bool                `json:"supported"`
	Variables  []VariableInfo      `json:"variables"`
	Templates  []TemplateResponse  `json:"templates"`
	Automation *AutomationResponse `json:"automation"`
}

// SupportedTriggers são os gatilhos de automação desta feature. Cobrança e
// lembrete já existem em Configurações > WhatsApp (company_settings): o catálogo
// só fornece templates para eles, com o formato de BillingBodyLayout.
var SupportedTriggers = []Trigger{TriggerBirthday}

// BirthdayPreview mostra o alcance da automação de aniversário no mês.
// EligibleBirthdays conta só quem tem WhatsApp e opt-in.
type BirthdayPreview struct {
	Month              int   `json:"month"`
	TotalBirthdays     int64 `json:"total_birthdays"`
	EligibleBirthdays  int64 `json:"eligible_birthdays"`
	EstimatedCostCents int64 `json:"estimated_cost_cents"`
}

// OptInRequest registra o consentimento do cliente para marketing no WhatsApp.
type OptInRequest struct {
	OptIn bool `json:"opt_in"`
}

// OptInResponse é o estado do consentimento após a mudança.
type OptInResponse struct {
	CustomerID uuid.UUID  `json:"customer_id"`
	OptIn      bool       `json:"opt_in"`
	OptInAt    *time.Time `json:"opt_in_at"`
	OptOutAt   *time.Time `json:"opt_out_at"`
}

// ---------------------------------------------------------------------------
// Datas e telefone
// ---------------------------------------------------------------------------

// BirthdayMatch devolve mês/dia a buscar e se 29/02 entra hoje (28/02 de ano não bissexto).
func BirthdayMatch(localDate time.Time) (month, day int, feb29Today bool) {
	month, day = int(localDate.Month()), localDate.Day()
	leap := time.Date(localDate.Year(), 2, 29, 0, 0, 0, 0, time.UTC).Month() == time.February
	return month, day, month == 2 && day == 28 && !leap
}

// FirstName devolve o primeiro nome com a inicial maiúscula.
func FirstName(full string) string {
	f := strings.Fields(full)
	if len(f) == 0 {
		return ""
	}
	r := []rune(strings.ToLower(f[0]))
	r[0] = []rune(strings.ToUpper(string(r[0])))[0]
	return string(r)
}

// NormalizePhone deixa só dígitos e prefixa 55 em números brasileiros sem DDI.
// Devolve "" quando não parece um celular válido.
func NormalizePhone(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := strings.TrimLeft(b.String(), "0")
	switch {
	case len(d) == 10 || len(d) == 11:
		return "55" + d
	case (len(d) == 12 || len(d) == 13) && strings.HasPrefix(d, "55"):
		return d
	default:
		return ""
	}
}
