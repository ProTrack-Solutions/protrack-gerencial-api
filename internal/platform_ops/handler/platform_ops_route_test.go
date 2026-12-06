package handler

import (
	"net/http"
	"testing"

	planInvitesHandler "github.com/ProTrack-Solutions/protrack-api/internal/plan_invites/handler"
	platformHandler "github.com/ProTrack-Solutions/protrack-api/internal/platform/handler"
	"github.com/gin-gonic/gin"
)

// As rotas /platform vêm de três módulos: o Gin entra em pânico na subida da
// API se alguma colidir. O teste registra todas juntas, como o main.
func TestRegisterRoutesSemConflito(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1")

	platformHandler.NewHandler(nil, nil, nil).RegisterRoutes(api)
	planInvitesHandler.NewHandler(nil, nil, nil).RegisterRoutes(api)
	NewHandler(nil, nil, nil).RegisterRoutes(api)

	want := map[string]bool{
		"GET /api/v1/platform/companies":                          true,
		"GET /api/v1/platform/companies/count":                    true,
		"POST /api/v1/platform/companies/status":                  true,
		"PUT /api/v1/platform/companies/:id/subscription/plan":    true,
		"POST /api/v1/platform/companies/:id/subscription/extend": true,
		"GET /api/v1/platform/subscriptions":                      true,
		"GET /api/v1/platform/users/count":                        true,
		"POST /api/v1/platform/users/:id/password-reset":          true,
		"PUT /api/v1/platform/admins/:id/status":                  true,
		"DELETE /api/v1/platform/announcements/:id":               true,
		"GET /api/v1/platform/audit-log":                          true,
		"GET /api/v1/platform/plans":                              true,
		"GET /api/v1/platform/plan-invites":                       true,
	}
	for _, route := range r.Routes() {
		delete(want, route.Method+" "+route.Path)
	}
	for missing := range want {
		t.Errorf("rota não registrada: %s", missing)
	}
}

func TestListParams(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		query    string
		paginate bool
		page     int
		perPage  int
	}{
		{query: "", paginate: false},
		{query: "page=2&per_page=50", paginate: true, page: 2, perPage: 50},
		{query: "per_page=10", paginate: true, perPage: 10},
	}
	for _, tt := range tests {
		c, _ := gin.CreateTestContext(nil)
		c.Request, _ = http.NewRequest(http.MethodGet, "/?search=ana&status=ACTIVE&"+tt.query, nil)
		p := listParams(c)
		if p.Search != "ana" || p.Status != "ACTIVE" {
			t.Errorf("%q: filtros = %+v", tt.query, p)
		}
		if p.Paginate != tt.paginate || p.Page != tt.page || p.PerPage != tt.perPage {
			t.Errorf("%q: paginação = %+v", tt.query, p)
		}
	}
}
