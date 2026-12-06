package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPlatformAudit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const actor = "6f1c2d3e-0000-4000-8000-000000000001"
	const target = "6f1c2d3e-0000-4000-8000-0000000000aa"

	var got []PlatformAuditEvent
	r := gin.New()
	api := r.Group("/api/v1")
	api.Use(PlatformAudit(func(_ context.Context, e PlatformAuditEvent) error {
		got = append(got, e)
		return nil
	}))
	auth := func(c *gin.Context) { c.Set("sub", actor) }
	var seenBody string
	api.PUT("/platform/users/:id/status", auth, func(c *gin.Context) {
		b, _ := io.ReadAll(c.Request.Body)
		seenBody = string(b)
		c.Status(http.StatusNoContent)
	})
	api.POST("/platform/companies/status", auth, func(c *gin.Context) { c.Status(http.StatusOK) })
	api.POST("/platform/admins", auth, func(c *gin.Context) { c.Status(http.StatusConflict) })
	api.GET("/platform/users", auth, func(c *gin.Context) { c.Status(http.StatusOK) })
	api.POST("/sales", auth, func(c *gin.Context) { c.Status(http.StatusOK) })

	do := func(method, path, body string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		r.ServeHTTP(httptest.NewRecorder(), req)
	}

	do(http.MethodPut, "/api/v1/platform/users/"+target+"/status", `{"status":"INACTIVE","password":"segredo"}`)
	do(http.MethodPost, "/api/v1/platform/companies/status", `{"id":"`+target+`","status":"ACTIVE"}`)
	do(http.MethodPost, "/api/v1/platform/admins", `{"email":"a@b.com"}`) // 409: não registra
	do(http.MethodGet, "/api/v1/platform/users", "")                      // leitura: não registra
	do(http.MethodPost, "/api/v1/sales", `{}`)                            // fora do /platform

	if len(got) != 2 {
		t.Fatalf("eventos = %d, esperado 2: %+v", len(got), got)
	}
	if seenBody == "" || !strings.Contains(seenBody, "segredo") {
		t.Errorf("o handler precisa receber o corpo original, recebeu %q", seenBody)
	}

	e := got[0]
	if e.Action != "PUT /users/:id/status" || e.ActorID.String() != actor || e.StatusCode != http.StatusNoContent {
		t.Errorf("evento inesperado: %+v", e)
	}
	if e.TargetID == nil || e.TargetID.String() != target {
		t.Errorf("target = %v, esperado %s", e.TargetID, target)
	}
	if strings.Contains(e.Payload, "segredo") || !strings.Contains(e.Payload, `"status":"INACTIVE"`) {
		t.Errorf("payload sem segredos esperado, veio %s", e.Payload)
	}

	if got[1].Action != "POST /companies/status" || got[1].TargetID == nil || got[1].TargetID.String() != target {
		t.Errorf("alvo pelo id do corpo esperado: %+v", got[1])
	}
}
