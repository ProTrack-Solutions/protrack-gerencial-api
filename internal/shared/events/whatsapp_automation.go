package events

import "github.com/google/uuid"

// WhatsAppAutomation é um envio de automação (aniversário etc.) na fila
// whatsapp.automacao. Values traz o valor de cada chave de variável.
type WhatsAppAutomation struct {
	DispatchID     uuid.UUID         `json:"dispatch_id"`
	CompanyID      uuid.UUID         `json:"company_id"`
	TemplateID     uuid.UUID         `json:"template_id"`
	RecipientPhone string            `json:"recipient_phone"`
	Values         map[string]string `json:"values"`
}
