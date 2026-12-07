package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Documentos legais que o usuário aceita no cadastro.
const (
	DocumentTerms   = "terms"
	DocumentPrivacy = "privacy"
)

var ErrTermsNotAccepted = errors.New("é preciso aceitar os Termos de Uso e a Política de Privacidade")

// Acceptance é o aceite dos documentos legais, com as versões dos textos
// que o usuário viu na tela.
type Acceptance struct {
	TermsVersion   string
	PrivacyVersion string
	IP             string
	UserAgent      string
}

// AnonymizeResult resume uma execução da rotina de anonimização.
type AnonymizeResult struct {
	Users     int64 `json:"users"`
	Customers int64 `json:"customers"`
	Companies int64 `json:"companies"`
}

type ExportedUser struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Username    string     `json:"username"`
	Role        string     `json:"role"`
	LastLoginAt *time.Time `json:"last_login_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type ExportedCompany struct {
	ID                  uuid.UUID `json:"id"`
	Name                string    `json:"name"`
	TradeName           string    `json:"trade_name"`
	Document            string    `json:"document"`
	Email               string    `json:"email"`
	Phone               string    `json:"phone"`
	Website             string    `json:"website"`
	AddressStreet       string    `json:"address_street"`
	AddressNumber       string    `json:"address_number"`
	AddressComplement   string    `json:"address_complement"`
	AddressNeighborhood string    `json:"address_neighborhood"`
	AddressCity         string    `json:"address_city"`
	AddressState        string    `json:"address_state"`
	AddressZipcode      string    `json:"address_zipcode"`
	AddressCountry      string    `json:"address_country"`
	CreatedAt           time.Time `json:"created_at"`
}

type ExportedAcceptance struct {
	Document   string    `json:"document"`
	Version    string    `json:"version"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
	AcceptedAt time.Time `json:"accepted_at"`
}

// DataExport é a cópia dos dados pessoais do titular (LGPD art. 18, II e V).
type DataExport struct {
	GeneratedAt time.Time            `json:"generated_at"`
	User        ExportedUser         `json:"user"`
	Company     ExportedCompany      `json:"company"`
	Acceptances []ExportedAcceptance `json:"legal_acceptances"`
	Notice      string               `json:"notice"`
}
