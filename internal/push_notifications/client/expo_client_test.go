package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/domain"
)

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient("segredo")
	c.baseURL = srv.URL
	c.retryDelay = 0
	return c
}

func TestSend(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/send" || r.Header.Get("Authorization") != "Bearer segredo" {
			t.Errorf("requisição inesperada: %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var got []domain.Message
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil || len(got) != 2 {
			t.Errorf("corpo inesperado: %v %v", got, err)
		}
		_, _ = w.Write([]byte(`{"data":[{"status":"ok","id":"1"},{"status":"error","message":"x","details":{"error":"DeviceNotRegistered"}}]}`))
	})

	tickets, err := c.Send(context.Background(), []domain.Message{{To: "a"}, {To: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if tickets[0].ID != "1" || tickets[1].Details.Error != domain.ErrorDeviceNotRegistered {
		t.Fatalf("tickets = %+v", tickets)
	}
}

func TestSend_RetriesTemporaryErrors(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"status":"ok","id":"1"}]}`))
	})
	if _, err := c.Send(context.Background(), []domain.Message{{To: "a"}}); err != nil || calls != 2 {
		t.Fatalf("err = %v, chamadas = %d", err, calls)
	}
}

func TestSend_Errors(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		temporary bool
		calls     int
	}{
		{"fora do ar", 503, ``, true, maxAttempts},
		{"recusado", 400, `{"errors":[{"code":"UNAUTHORIZED","message":"no"}]}`, false, 1},
		{"tickets a menos", 200, `{"data":[]}`, false, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			_, err := c.Send(context.Background(), []domain.Message{{To: "a"}})
			if err == nil || errors.Is(err, ErrTemporary) != tc.temporary || calls != tc.calls {
				t.Fatalf("err = %v, chamadas = %d", err, calls)
			}
		})
	}
}
