package domain

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func ptr(s string) *string { return &s }

func validBirthday() CreatePlatformTemplateRequest {
	return CreatePlatformTemplateRequest{
		Name:            "aniversario_cupom",
		Category:        "marketing",
		HeaderText:      ptr("{{1}}"),
		HeaderVariable:  ptr("company_name"),
		BodyText:        "Feliz aniversário, {{1}}! Ganhe {{2}} na sua próxima compra.",
		Variables:       []Variable{VarCustomerFirstName, VarCustomText},
		FooterText:      ptr("Responda SAIR para não receber"),
		AllowedTriggers: []Trigger{TriggerBirthday},
	}
}

func TestCreatePlatformTemplateRequest_Validate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(r *CreatePlatformTemplateRequest)
		wantErr error
	}{
		{name: "válido", mutate: func(r *CreatePlatformTemplateRequest) {}},
		{name: "nome com maiúscula", mutate: func(r *CreatePlatformTemplateRequest) { r.Name = "Aniversario" }, wantErr: ErrInvalidName},
		{name: "categoria authentication", mutate: func(r *CreatePlatformTemplateRequest) { r.Category = "authentication" }, wantErr: ErrInvalidCategory},
		{name: "corpo vazio", mutate: func(r *CreatePlatformTemplateRequest) { r.BodyText = "" }, wantErr: ErrBodyRequired},
		{name: "pula {{2}}", mutate: func(r *CreatePlatformTemplateRequest) {
			r.BodyText = "Oi {{1}}, veja {{3}} hoje."
		}, wantErr: ErrPlaceholderSequence},
		{name: "chaves a menos", mutate: func(r *CreatePlatformTemplateRequest) { r.Variables = r.Variables[:1] }, wantErr: ErrVariablesMismatch},
		{name: "começa com variável", mutate: func(r *CreatePlatformTemplateRequest) {
			r.BodyText = "{{1}}, feliz aniversário! Ganhe {{2}} hoje."
		}, wantErr: ErrBodyEdgeVariable},
		{name: "termina com variável", mutate: func(r *CreatePlatformTemplateRequest) {
			r.BodyText = "Feliz aniversário, {{1}}! Ganhe {{2}}"
		}, wantErr: ErrBodyEdgeVariable},
		{name: "cabeçalho com {{2}}", mutate: func(r *CreatePlatformTemplateRequest) { r.HeaderText = ptr("Oi {{2}}") }, wantErr: ErrHeaderPlaceholder},
		{name: "cabeçalho com variável sem chave", mutate: func(r *CreatePlatformTemplateRequest) { r.HeaderVariable = nil }, wantErr: ErrHeaderVariable},
		{name: "chave de cabeçalho sem variável", mutate: func(r *CreatePlatformTemplateRequest) { r.HeaderText = ptr("Parabéns!") }, wantErr: ErrHeaderVariable},
		{name: "rodapé com variável", mutate: func(r *CreatePlatformTemplateRequest) { r.FooterText = ptr("Loja {{1}}") }, wantErr: ErrFooterVariable},
		{name: "chave desconhecida", mutate: func(r *CreatePlatformTemplateRequest) { r.Variables[1] = "cpf" }, wantErr: ErrUnknownVariable},
		{name: "sem finalidade", mutate: func(r *CreatePlatformTemplateRequest) { r.AllowedTriggers = nil }, wantErr: ErrTriggersRequired},
		{name: "finalidade desconhecida", mutate: func(r *CreatePlatformTemplateRequest) { r.AllowedTriggers = []Trigger{"natal"} }, wantErr: ErrUnknownTrigger},
		{name: "valor no aniversário", mutate: func(r *CreatePlatformTemplateRequest) { r.Variables[1] = VarAmount }, wantErr: ErrVariableNotInTrigger},
		{name: "cobrança fora do formato do envio atual", mutate: func(r *CreatePlatformTemplateRequest) {
			r.Variables[1] = VarAmount
			r.AllowedTriggers = []Trigger{TriggerSaleOverdue}
		}, wantErr: ErrBillingLayout},
		{name: "cobrança e lembrete no formato do envio atual", mutate: func(r *CreatePlatformTemplateRequest) {
			r.Category = "utility"
			r.BodyText = "Olá {{1}}, a parcela da compra de {{2}} no valor de R$ {{3}} venceu em {{4}}. Dúvidas: {{5}}."
			r.Variables = slices.Clone(BillingBodyLayout)
			r.AllowedTriggers = []Trigger{TriggerSaleOverdue, TriggerDueReminder}
		}},
		{name: "cobrança com cabeçalho sem nome da empresa", mutate: func(r *CreatePlatformTemplateRequest) {
			r.HeaderText = ptr("Aviso de cobrança")
			r.HeaderVariable = nil
			r.BodyText = "Olá {{1}}, a parcela da compra de {{2}} no valor de R$ {{3}} venceu em {{4}}. Dúvidas: {{5}}."
			r.Variables = slices.Clone(BillingBodyLayout)
			r.AllowedTriggers = []Trigger{TriggerDueReminder}
		}, wantErr: ErrBillingLayout},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := validBirthday()
			tt.mutate(&r)
			r.Normalize()
			if err := r.Validate(); !errors.Is(err, tt.wantErr) {
				t.Fatalf("erro = %v, esperado %v", err, tt.wantErr)
			}
		})
	}
}

func TestNormalize_Defaults(t *testing.T) {
	r := CreatePlatformTemplateRequest{Name: " aniversario ", Category: " MARKETING ", HeaderText: ptr("  ")}
	r.Normalize()
	if r.Name != "aniversario" || r.Category != "marketing" || r.LanguageCode != "pt_BR" || r.DisplayName != "aniversario" || r.HeaderText != nil {
		t.Fatalf("normalize inesperado: %+v", r)
	}
}

func TestTemplateResponse_CompatibleWith(t *testing.T) {
	company := uuid.New()
	catalog := TemplateResponse{Variables: []Variable{VarCustomerFirstName}, AllowedTriggers: []Trigger{TriggerBirthday}}
	if !catalog.CompatibleWith(TriggerBirthday) {
		t.Fatal("catálogo com a finalidade deveria servir")
	}
	if catalog.CompatibleWith(TriggerSaleOverdue) {
		t.Fatal("catálogo sem a finalidade não deveria servir")
	}

	own := TemplateResponse{CompanyID: &company, Variables: []Variable{VarCustomerFirstName}}
	if !own.CompatibleWith(TriggerSaleOverdue) {
		t.Fatal("template próprio com variáveis disponíveis deveria servir em qualquer gatilho")
	}
	own.Variables = []Variable{VarAmount}
	if own.CompatibleWith(TriggerBirthday) {
		t.Fatal("template próprio com valor não serve no aniversário")
	}
}

func TestTemplateResponse_BuildParams(t *testing.T) {
	tpl := TemplateResponse{HeaderVariable: ptr("company_name"), Variables: []Variable{VarCustomerFirstName, VarCustomText}}
	header, body := tpl.BuildParams(MetaVariablesInput{
		VarCompanyName: "Loja", VarCustomerFirstName: "Maria", VarCustomText: "10%",
	})
	if header["1"] != "Loja" || body["1"] != "Maria" || body["2"] != "10%" || len(body) != 2 {
		t.Fatalf("params inesperados: header=%v body=%v", header, body)
	}
}

func TestUpsertAutomationRequest_Validate(t *testing.T) {
	withCustom := TemplateResponse{Variables: []Variable{VarCustomText}}
	plain := TemplateResponse{Variables: []Variable{VarCustomerFirstName}}

	r := UpsertAutomationRequest{SendHour: 9, StaticValues: map[string]string{"custom_text": "  10%  ", "lixo": "x"}}
	if err := r.Validate(withCustom); err != nil {
		t.Fatal(err)
	}
	if len(r.StaticValues) != 1 || r.StaticValues["custom_text"] != "10%" {
		t.Fatalf("static_values não foram limpos: %v", r.StaticValues)
	}

	r = UpsertAutomationRequest{SendHour: 9}
	if err := r.Validate(withCustom); !errors.Is(err, ErrCustomTextRequired) {
		t.Fatalf("esperava ErrCustomTextRequired, veio %v", err)
	}
	r = UpsertAutomationRequest{SendHour: 24}
	if err := r.Validate(plain); !errors.Is(err, ErrInvalidSendHour) {
		t.Fatalf("esperava ErrInvalidSendHour, veio %v", err)
	}
	r = UpsertAutomationRequest{SendHour: 8, StaticValues: map[string]string{"custom_text": "x"}}
	if err := r.Validate(plain); err != nil || len(r.StaticValues) != 0 {
		t.Fatalf("template sem custom_text deveria descartar valores: %v %v", err, r.StaticValues)
	}
}

func TestBirthdayMatch(t *testing.T) {
	tests := []struct {
		date      time.Time
		month     int
		day       int
		feb29Also bool
	}{
		{time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), 12, 22, false},
		{time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC), 2, 28, true},  // não bissexto
		{time.Date(2028, 2, 28, 0, 0, 0, 0, time.UTC), 2, 28, false}, // bissexto
		{time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC), 2, 29, false},
	}
	for _, tt := range tests {
		m, d, f := BirthdayMatch(tt.date)
		if m != tt.month || d != tt.day || f != tt.feb29Also {
			t.Fatalf("%s: (%d,%d,%v), esperado (%d,%d,%v)", tt.date.Format("2006-01-02"), m, d, f, tt.month, tt.day, tt.feb29Also)
		}
	}
}

func TestNormalizePhone(t *testing.T) {
	tests := map[string]string{
		"(11) 98888-7777":   "5511988887777",
		"11 3333-4444":      "551133334444",
		"+55 11 98888-7777": "5511988887777",
		"011988887777":      "5511988887777",
		"12345":             "",
		"":                  "",
	}
	for in, want := range tests {
		if got := NormalizePhone(in); got != want {
			t.Fatalf("NormalizePhone(%q) = %q, esperado %q", in, got, want)
		}
	}
}

func TestFirstName(t *testing.T) {
	if got := FirstName("  maria   souza "); got != "Maria" {
		t.Fatalf("FirstName = %q", got)
	}
	if got := FirstName(""); got != "" {
		t.Fatalf("FirstName vazio = %q", got)
	}
}
