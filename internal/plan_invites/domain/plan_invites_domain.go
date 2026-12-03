package domain

import (
	"errors"
	"time"

	plansDomain "github.com/ProTrack-Solutions/protrack-api/internal/plans/domain"
	"github.com/google/uuid"
)

var (
	ErrInvalidMaxUses   = errors.New("max_uses deve ser maior que zero")
	ErrExpiresInThePast = errors.New("expires_at deve ser uma data futura")
)

// Status de um convite, calculado a partir dos campos gravados.
const (
	StatusActive    = "active"
	StatusExpired   = "expired"
	StatusRevoked   = "revoked"
	StatusExhausted = "exhausted" // todos os usos já foram consumidos
)

// CreatePlanInviteRequest gera um link de assinatura para um plano (normalmente
// um plano privado criado para um cliente específico).
type CreatePlanInviteRequest struct {
	PlanID uuid.UUID `json:"plan_id" binding:"required"`
	// Quantas vezes o link pode ser usado. 0 ou omitido = 1.
	MaxUses   int32      `json:"max_uses"`
	ExpiresAt *time.Time `json:"expires_at"` // opcional; sem data o link não expira
	Note      string     `json:"note"`       // ex: nome do cliente, para identificar o link
}

// Normalize aplica o padrão de 1 uso e valida os campos.
func (r *CreatePlanInviteRequest) Normalize(now time.Time) error {
	if r.MaxUses == 0 {
		r.MaxUses = 1
	}
	if r.MaxUses < 0 {
		return ErrInvalidMaxUses
	}
	if r.ExpiresAt != nil && !r.ExpiresAt.After(now) {
		return ErrExpiresInThePast
	}
	return nil
}

type PlanInviteResponse struct {
	ID            uuid.UUID  `json:"id"`
	Token         string     `json:"token"`
	URL           string     `json:"url"` // link pronto para enviar ao cliente
	PlanID        uuid.UUID  `json:"plan_id"`
	MaxUses       int32      `json:"max_uses"`
	UsedCount     int32      `json:"used_count"`
	RemainingUses int32      `json:"remaining_uses"`
	Status        string     `json:"status"`
	ExpiresAt     *time.Time `json:"expires_at"`
	RevokedAt     *time.Time `json:"revoked_at"`
	Note          *string    `json:"note"`
	CreatedAt     time.Time  `json:"created_at"`
}

// PublicPlanInviteResponse é o que a tela de cadastro recebe ao abrir o link:
// o plano a ser assinado, sem o token nem dados internos do convite.
type PublicPlanInviteResponse struct {
	Plan          plansDomain.PlanResponse `json:"plan"`
	RemainingUses int32                    `json:"remaining_uses"`
	ExpiresAt     *time.Time               `json:"expires_at"`
}

// Reservation é um uso do convite reservado durante o cadastro.
type Reservation struct {
	InviteID uuid.UUID
	PlanID   uuid.UUID
}

// Status calcula o estado do convite. A ordem importa: revogado prevalece
// sobre expirado, que prevalece sobre esgotado.
func Status(revokedAt, expiresAt *time.Time, usedCount, maxUses int32, now time.Time) string {
	switch {
	case revokedAt != nil:
		return StatusRevoked
	case expiresAt != nil && !expiresAt.After(now):
		return StatusExpired
	case usedCount >= maxUses:
		return StatusExhausted
	default:
		return StatusActive
	}
}
