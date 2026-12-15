package request

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/valVK/tuiagger/internal/openapi"
)

// OAuthRedirectURL is where authorization servers send the user back. The
// port is fixed because most servers only accept pre-registered URLs.
const (
	oauthCallbackAddr = "127.0.0.1:8765"
	OAuthRedirectURL  = "http://" + oauthCallbackAddr + "/callback"
)

// OAuthConfig is everything needed to obtain one access token.
type OAuthConfig struct {
	Flow             string // one of openapi.Flow*
	AuthorizationURL string
	TokenURL         string
	ClientID         string
	ClientSecret     string
	Username         string
	Password         string
	Scopes           string // space-separated
}

// DiscoverOpenID fills in a config's endpoints from a discovery document.
func DiscoverOpenID(ctx context.Context, client HTTPClient, discoveryURL string, cfg OAuthConfig) (OAuthConfig, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return cfg, err
	}
	var doc struct {
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
	}
	if err := doJSON(client, req, &doc); err != nil {
		return cfg, fmt.Errorf("OpenID discovery: %w", err)
	}
	cfg.AuthorizationURL, cfg.TokenURL = doc.AuthorizationEndpoint, doc.TokenEndpoint
	return cfg, nil
}

// FetchToken obtains an access token. For the authorization code flow it
// calls openBrowser and waits for the redirect until ctx ends.
func FetchToken(ctx context.Context, client HTTPClient, cfg OAuthConfig, openBrowser func(string) error) (string, error) {
	form := url.Values{}
	if cfg.Scopes != "" {
		form.Set("scope", cfg.Scopes)
	}
	switch cfg.Flow {
	case openapi.FlowClientCredentials:
		form.Set("grant_type", "client_credentials")
	case openapi.FlowPassword:
		form.Set("grant_type", "password")
		form.Set("username", cfg.Username)
		form.Set("password", cfg.Password)
	case openapi.FlowAuthorizationCode:
		code, verifier, err := authorize(ctx, cfg, openBrowser)
		if err != nil {
			return "", err
		}
		form = url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"code_verifier": {verifier},
			"redirect_uri":  {OAuthRedirectURL},
		}
	default:
		return "", fmt.Errorf("flow %q can't be run from a terminal, paste a token instead", cfg.Flow)
	}
	return exchange(ctx, client, cfg, form)
}

// exchange posts a grant to the token endpoint.
func exchange(ctx context.Context, client HTTPClient, cfg OAuthConfig, form url.Values) (string, error) {
	if cfg.ClientSecret == "" {
		form.Set("client_id", cfg.ClientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	if cfg.ClientSecret != "" {
		// RFC 6749 2.3.1: both parts are form-encoded before Basic auth.
		req.SetBasicAuth(url.QueryEscape(cfg.ClientID), url.QueryEscape(cfg.ClientSecret))
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := doJSON(client, req, &token); err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	if token.AccessToken == "" {
		return "", errors.New("token response has no access_token")
	}
	return token.AccessToken, nil
}

func doJSON(client HTTPClient, req *http.Request, out any) error {
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		var failure struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &failure)
		detail := strings.TrimSpace(failure.Error + " " + failure.Description)
		return fmt.Errorf("%s %s", res.Status, Printable(detail))
	}
	return json.Unmarshal(body, out)
}

func randomToken() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails, see crypto/rand
	return base64.RawURLEncoding.EncodeToString(b)
}

// authorize runs the browser half of the authorization code flow with PKCE
// and returns the code and its verifier.
func authorize(ctx context.Context, cfg OAuthConfig, openBrowser func(string) error) (code, verifier string, err error) {
	target, err := url.Parse(cfg.AuthorizationURL)
	if err != nil {
		return "", "", err
	}
	// The URL comes from the spec and is handed to the OS to open.
	if target.Scheme != "https" && target.Scheme != "http" {
		return "", "", fmt.Errorf("refusing to open authorization URL %q", cfg.AuthorizationURL)
	}

	verifier = randomToken()
	challenge := sha256.Sum256([]byte(verifier))
	state := randomToken()
	q := target.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", OAuthRedirectURL)
	q.Set("state", state)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	q.Set("code_challenge_method", "S256")
	if cfg.Scopes != "" {
		q.Set("scope", cfg.Scopes)
	}
	target.RawQuery = q.Encode()

	listener, err := net.Listen("tcp", oauthCallbackAddr)
	if err != nil {
		return "", "", fmt.Errorf("waiting for the login redirect: %w", err)
	}
	type result struct {
		code string
		err  error
	}
	results := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		// Anything without our state isn't the answer to this login.
		if params.Get("state") != state {
			http.Error(w, "unexpected state", http.StatusBadRequest)
			return
		}
		res := result{code: params.Get("code")}
		message := "Signed in. You can close this tab and return to tuiagger."
		if res.code == "" {
			res.err = fmt.Errorf("authorization failed: %s", Printable(strings.TrimSpace(params.Get("error")+" "+params.Get("error_description"))))
			message = "Sign-in failed. Return to tuiagger for details."
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, message)
		select {
		case results <- res:
		default:
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go server.Serve(listener)
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(stop)
	}()

	if err := openBrowser(target.String()); err != nil {
		return "", "", fmt.Errorf("opening the browser: %w", err)
	}
	select {
	case res := <-results:
		return res.code, verifier, res.err
	case <-ctx.Done():
		return "", "", errors.New("timed out waiting for the browser login")
	}
}
