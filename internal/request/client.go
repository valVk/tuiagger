package request

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/valVK/tuiagger/internal/storage"
)

// HTTPClient is the DI seam for HTTP execution — this is the Go analogue
// of types/services.ts's HttpClient interface. *http.Client satisfies it
// directly, so production code needs no adapter, and tests can swap in any
// http.RoundTripper-backed fake or a plain function type.
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

type clientFunc func(*http.Request) (*http.Response, error)

func (f clientFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

// WithContext makes every request of client end with ctx.
func WithContext(ctx context.Context, client HTTPClient) HTTPClient {
	return clientFunc(func(req *http.Request) (*http.Response, error) { return client.Do(req.WithContext(ctx)) })
}

// DefaultTimeout applies when the settings don't name one.
const DefaultTimeout = 30 * time.Second

// ClientFor builds the HTTP client settings describe. If they are invalid,
// every request fails with the reason: falling back to defaults could
// bypass a proxy or skip a certificate check the user asked for.
func ClientFor(settings storage.Settings) HTTPClient {
	client, err := newClient(settings)
	if err != nil {
		return clientFunc(func(*http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("settings: %w", err)
		})
	}
	return client
}

func newClient(settings storage.Settings) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	switch settings.Proxy {
	case "": // HTTP_PROXY, HTTPS_PROXY and NO_PROXY
	case "none":
		transport.Proxy = nil
	default:
		proxy, err := url.Parse(settings.Proxy)
		if err != nil {
			return nil, fmt.Errorf("proxy: %w", err)
		}
		if proxy.Host == "" {
			return nil, fmt.Errorf("proxy %q must be a URL such as http://localhost:8888", settings.Proxy)
		}
		transport.Proxy = http.ProxyURL(proxy)
	}

	tlsConfig := &tls.Config{InsecureSkipVerify: settings.InsecureTLS}
	if settings.CACert != "" {
		pem, err := os.ReadFile(settings.CACert)
		if err != nil {
			return nil, fmt.Errorf("CA certificate: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("CA certificate: no PEM certificate in %s", settings.CACert)
		}
		tlsConfig.RootCAs = pool
	}
	if settings.ClientCert != "" || settings.ClientKey != "" {
		if settings.ClientCert == "" {
			return nil, errors.New("client key is set without a client certificate")
		}
		// Both may be in one file.
		cert, err := tls.LoadX509KeyPair(settings.ClientCert, cmp.Or(settings.ClientKey, settings.ClientCert))
		if err != nil {
			return nil, fmt.Errorf("client certificate: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}
	transport.TLSClientConfig = tlsConfig

	client := &http.Client{Transport: transport, Timeout: DefaultTimeout}
	if settings.TimeoutSeconds > 0 {
		client.Timeout = time.Duration(settings.TimeoutSeconds) * time.Second
	}
	if settings.NoRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return client, nil
}

// CheckSettings reports why requests would fail with these settings.
func CheckSettings(settings storage.Settings) error {
	_, err := newClient(settings)
	return err
}
