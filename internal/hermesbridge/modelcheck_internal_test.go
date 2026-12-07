package hermesbridge

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestModelCheckDistinguishesProviderAndGatewayAuth(t *testing.T) {
	for _, test := range []struct {
		name string
		code int
		body string
		want string
	}{
		{"provider auth failure", 500, `{"error":"HTTP 401: invalid x-api-key"}`, "failed"},
		{"gateway auth failure", 401, `{"error":"Unauthorized"}`, "unknown"},
		{"provider healthy", 200, `{"choices":[{"message":{"content":"OK"}}]}`, "ok"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(test.code)
				fmt.Fprint(w, test.body)
			}))
			defer s.Close()
			h := &hermes{base: s.URL, http: s.Client()}
			if got := h.modelCheck(context.Background()); got != test.want {
				t.Fatalf("model check = %q, want %q", got, test.want)
			}
		})
	}
}
