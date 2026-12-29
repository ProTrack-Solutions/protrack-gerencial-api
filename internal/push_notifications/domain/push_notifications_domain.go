package domain

type RegisterPushTokenRequest struct {
	Token    string `json:"token" binding:"required,max=255" example:"ExponentPushToken[xxxxxxxxxxxxxxxxxxxxxx]"`
	Platform string `json:"platform" binding:"required,oneof=ios android" enums:"ios,android" example:"ios"`
}

// Message é uma notificação no formato da API de push da Expo.
type Message struct {
	To        string            `json:"to"`
	Title     string            `json:"title"`
	Body      string            `json:"body"`
	Data      map[string]string `json:"data,omitempty"`
	Sound     string            `json:"sound,omitempty"`
	Priority  string            `json:"priority,omitempty"`
	ChannelID string            `json:"channelId,omitempty"`
	TTL       int               `json:"ttl,omitempty"`
}

// Ticket é a resposta da Expo para cada mensagem, na mesma ordem do envio.
type Ticket struct {
	ID      string       `json:"id"`
	Status  string       `json:"status"`
	Message string       `json:"message"`
	Details ErrorDetails `json:"details"`
}

// Receipt é o resultado da entrega à Apple/Google, disponível minutos depois.
type Receipt struct {
	Status  string       `json:"status"`
	Message string       `json:"message"`
	Details ErrorDetails `json:"details"`
}

type ErrorDetails struct {
	Error string `json:"error"`
}

// ErrorDeviceNotRegistered: o app foi desinstalado ou o token deixou de valer.
const ErrorDeviceNotRegistered = "DeviceNotRegistered"
