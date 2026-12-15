package request

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/valVK/tuiagger/internal/openapi"
)

func TestAuthorizationCodeFlowWithPKCE(t *testing.T) {
	var challenge string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || r.Form.Get("code") != "CODE" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"access_token": "T"})
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cfg := OAuthConfig{Flow: openapi.FlowAuthorizationCode, AuthorizationURL: "https://login.test/auth", TokenURL: srv.URL, ClientID: "id"}
	browser := func(target string) error {
		u, _ := url.Parse(target)
		challenge = u.Query().Get("code_challenge")
		forged, err := http.Get(OAuthRedirectURL + "?code=EVIL&state=wrong")
		if err != nil {
			return err
		}
		forged.Body.Close()
		if forged.StatusCode != http.StatusBadRequest {
			t.Errorf("a redirect with a wrong state was accepted")
		}
		res, err := http.Get(OAuthRedirectURL + "?code=CODE&state=" + u.Query().Get("state"))
		if err != nil {
			return err
		}
		return res.Body.Close()
	}
	token, err := FetchToken(ctx, srv.Client(), cfg, browser)
	if err != nil || token != "T" {
		t.Errorf("got %q, %v", token, err)
	}

	cfg.AuthorizationURL = "file:///etc/passwd"
	if _, err := FetchToken(ctx, srv.Client(), cfg, func(string) error { t.Error("browser opened"); return nil }); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Errorf("unexpected error %v", err)
	}
}
