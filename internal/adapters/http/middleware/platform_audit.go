package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// PlatformAuditEvent é uma alteração feita pelo painel adm (grupo /platform).
type PlatformAuditEvent struct {
	ActorID    uuid.UUID
	Action     string // "PUT /companies/:id"
	Path       string // caminho real da requisição
	TargetID   *uuid.UUID
	Payload    string // corpo, sem senhas/tokens
	StatusCode int
	IP         string
}

// PlatformAuditFunc grava o evento (platform_ops.Service.RecordAudit).
type PlatformAuditFunc func(ctx context.Context, e PlatformAuditEvent) error

const (
	platformPrefix     = "/api/v1/platform"
	auditMaxBody       = 64 << 10 // corpo maior que isso não é guardado
	auditMaxPayloadLen = 4000
)

// Chaves que nunca vão para o log de auditoria.
var auditSecretKeys = map[string]bool{
	"password": true, "password_hash": true, "new_password": true, "current_password": true,
	"token": true, "access_token": true, "refresh_token": true, "secret": true, "api_key": true,
}

// PlatformAudit registra toda alteração bem-sucedida feita no grupo /platform:
// quem fez (sub do token do admin), a rota, o alvo (:id) e o corpo sem segredos.
// Fica no grupo /api/v1 inteiro e ignora o resto, então cobre também as rotas
// /platform registradas por outros módulos (planos, convites).
func PlatformAudit(record PlatformAuditFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if !strings.HasPrefix(path, platformPrefix+"/") || !isWrite(c.Request.Method) {
			c.Next()
			return
		}

		var body []byte
		if c.Request.Body != nil && c.Request.ContentLength <= auditMaxBody {
			body, _ = io.ReadAll(io.LimitReader(c.Request.Body, auditMaxBody+1))
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
			if len(body) > auditMaxBody {
				body = nil
			}
		}

		c.Next()

		status := c.Writer.Status()
		actorID, err := uuid.Parse(c.GetString("sub"))
		route := c.FullPath()
		if err != nil || route == "" || status >= http.StatusBadRequest {
			return
		}

		event := PlatformAuditEvent{
			ActorID:    actorID,
			Action:     c.Request.Method + " " + strings.TrimPrefix(route, platformPrefix),
			Path:       path,
			TargetID:   auditTarget(c, body),
			Payload:    sanitizePayload(body),
			StatusCode: status,
			IP:         c.ClientIP(),
		}
		// A resposta já foi decidida: a gravação não depende do contexto da requisição
		if err := record(context.WithoutCancel(c.Request.Context()), event); err != nil {
			log.Error().Err(err).Str("action", event.Action).Msg("falha ao gravar auditoria da plataforma")
		}
	}
}

func isWrite(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// auditTarget é o :id da rota; sem ele, o campo "id" do corpo (ex.: POST /companies/status).
func auditTarget(c *gin.Context, body []byte) *uuid.UUID {
	if id, err := uuid.Parse(c.Param("id")); err == nil {
		return &id
	}
	var v struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &v) == nil {
		if id, err := uuid.Parse(v.ID); err == nil {
			return &id
		}
	}
	return nil
}

func sanitizePayload(body []byte) string {
	if len(bytes.TrimSpace(body)) == 0 {
		return ""
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return ""
	}
	out, err := json.Marshal(redact(v))
	if err != nil || len(out) > auditMaxPayloadLen {
		return ""
	}
	return string(out)
}

func redact(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if auditSecretKeys[strings.ToLower(k)] {
				t[k] = "***"
				continue
			}
			t[k] = redact(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = redact(t[i])
		}
		return t
	}
	return v
}
