package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPlatformToken(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name   string
		header string
		cookie string
		want   string
	}{
		{name: "bearer", header: "Bearer abc", want: "abc"},
		{name: "cookie", cookie: "xyz", want: "xyz"},
		{name: "header tem prioridade", header: "Bearer abc", cookie: "xyz", want: "abc"},
		{name: "header sem Bearer não cai no cookie", header: "Basic abc", cookie: "xyz", want: ""},
		{name: "nada", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "platform_access_token", Value: tt.cookie})
			}
			c.Request = req

			if got := platformToken(c); got != tt.want {
				t.Fatalf("token = %q, esperado %q", got, tt.want)
			}
		})
	}
}
