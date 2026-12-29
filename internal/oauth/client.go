package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// documentTime is how long the document of an application can take, with everything.
	documentTime = 5 * time.Second
	// maxDocument is what the draft of the standard recommends.
	maxDocument = 5 << 10
	// parallelDocuments keeps people from using this server to send many requests.
	parallelDocuments = 4
	maxAddress        = 500
)

// Client is an application, as the document at its identifier describes it.
type Client struct {
	ID   string
	Name string
	// Host is where the document is. It is all that is certain about an application.
	Host      string
	redirects []string
}

// Clients reads the documents of applications.
type Clients struct {
	http   *http.Client
	places chan struct{}
	// local allows http:// on the own machine. It is for development, and only if Plotgres has such an address itself.
	local bool
}

// NewClients returns Clients for a Plotgres with this public address.
func NewClients(public address.Public) *Clients {
	local := public.IsPlainHTTP()
	return newClients(local, func(ctx context.Context, host string, port uint16) (net.Conn, error) {
		if local && config.IsLocalhost(host) {
			return pgdial.NewDialer([]string{host}, nil).Dial(ctx, host, port) // Listed, because of OrbStack: see ADR 8.
		}
		return pgdial.NewPublicDialer().Dial(ctx, host, port)
	})
}

func newClients(local bool, dial func(ctx context.Context, host string, port uint16) (net.Conn, error)) *Clients {
	return &Clients{
		local: local, places: make(chan struct{}, parallelDocuments),
		http: &http.Client{
			Timeout: documentTime,
			Transport: &http.Transport{ // No proxy, which would get around the check of the address.
				DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
					host, service, err := net.SplitHostPort(address)
					if err != nil {
						return nil, err
					}
					port, err := strconv.ParseUint(service, 10, 16)
					if err != nil {
						return nil, err
					}
					return dial(ctx, host, uint16(port))
				},
				ForceAttemptHTTP2: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10,
			},
			// Whoever can redirect on a host would otherwise choose the document.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

var (
	errNoClient = server.Invalid("invalid_client",
		"Plotgres does not know this application, because its identifier is not the address of a document about it. It may need another way to connect: make an access token for it in your account.")
	errRedirect = server.Invalid("invalid_redirect_uri", "The application wants the answer at an address that is not its own, so nothing was sent there. Do not try again unless you trust it.")
	errBusy     = &server.APIError{Status: http.StatusServiceUnavailable, Code: "busy", Message: "Too many applications are connecting right now. Try again in a moment."}
)

// errDocument says that an application cannot be identified. The log has the reason.
func errDocument(host string) *server.APIError {
	return &server.APIError{Status: http.StatusBadGateway, Code: "client_unavailable",
		Message: "Plotgres could not read at " + host + " what this application is. Try again in a moment. If it happens again, the server log says why."}
}

// HostOf checks the identifier of an application, and returns its host as config.ApplicationHost does.
func (c *Clients) HostOf(id string) (string, error) {
	parsed, err := url.Parse(id)
	if err != nil || len(id) > maxAddress || parsed.User != nil || strings.ContainsAny(id, `?#\`) || strings.ContainsFunc(id, notVisible) ||
		parsed.String() != id || len(parsed.Path) < 2 || path.Clean(parsed.Path) != strings.TrimSuffix(parsed.Path, "/") {
		return "", errNoClient
	}
	isLocal := c.local && parsed.Scheme == "http" && config.IsLocalhost(parsed.Hostname())
	if parsed.Scheme != "https" && !isLocal {
		return "", errNoClient
	}
	host, err := config.ApplicationHost(parsed.Host)
	if err != nil || host != parsed.Host { // One way to write it, because the standard compares letters.
		return "", errNoClient
	}
	return host, nil
}

// notVisible is for what has no place in an address.
func notVisible(r rune) bool { return r <= ' ' || r > '~' }

// Read fetches the document of an application, whose host HostOf returned and somebody allowed. cause is for the log.
func (c *Clients) Read(ctx context.Context, id, host string) (client Client, cause, err error) {
	select {
	case c.places <- struct{}{}:
		defer func() { <-c.places }()
	default:
		return client, nil, errBusy
	}
	client, cause = c.read(ctx, id, host)
	if cause != nil {
		return client, cause, errDocument(host)
	}
	return client, nil, nil
}

func (c *Clients) read(ctx context.Context, id, host string) (client Client, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, id, http.NoBody)
	if err != nil {
		return client, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Plotgres")
	response, err := c.http.Do(request)
	if err != nil {
		if refused := new(pgdial.Error); errors.As(err, &refused) {
			return client, errors.New(refused.Detail())
		}
		return client, err
	}
	defer func() { _ = response.Body.Close() }()
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	isJSON := mediaType == "application/json" || strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json")
	if response.StatusCode != http.StatusOK || err != nil || !isJSON {
		return client, fmt.Errorf("the answer has the status %d and is not a document in JSON", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxDocument+1))
	if err != nil {
		return client, err
	}
	if len(body) > maxDocument {
		return client, fmt.Errorf("the document has more than %d bytes", maxDocument)
	}
	return readDocument(body, id, host)
}

func readDocument(body []byte, id, host string) (client Client, err error) {
	var document struct {
		ClientID     string          `json:"client_id"`
		Name         string          `json:"client_name"`
		RedirectURIs []string        `json:"redirect_uris"`
		AuthMethod   *string         `json:"token_endpoint_auth_method"`
		Secret       json.RawMessage `json:"client_secret"`
	}
	if json.Unmarshal(body, &document) != nil {
		return client, errors.New("the document is not JSON of the expected form")
	}
	name := strings.TrimSpace(document.Name)
	switch {
	case document.ClientID != id:
		return client, errors.New("the client_id of the document is another one than its address")
	case server.CheckLine("client_name", name, 1, 100) != nil || strings.ContainsFunc(name, isHidden):
		return client, errors.New("the client_name of the document is missing, too long or has characters that nobody can see")
	case len(document.RedirectURIs) == 0:
		return client, errors.New("the document has no redirect_uris")
	case document.AuthMethod != nil && *document.AuthMethod != "none", document.Secret != nil:
		return client, errors.New("the application wants to prove itself with a secret or a key, which Plotgres does not support")
	}
	return Client{id, name, host, document.RedirectURIs}, nil
}

// isHidden finds characters that change how the text around them looks.
func isHidden(r rune) bool { return unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co) }

// CheckRedirect reports whether the answer may go to an address. onComputer is true if a program on the computer of the
// person waits there, which could be any.
func (c Client) CheckRedirect(address string) (onComputer bool, err error) {
	parsed, parseErr := url.Parse(address)
	if parseErr != nil || len(address) > maxAddress || parsed.User != nil || strings.ContainsAny(address, `#\`) || strings.ContainsFunc(address, notVisible) {
		return false, errRedirect
	}
	onComputer = parsed.Scheme == "http" && isLoopback(parsed.Hostname())
	isOwn := parsed.Scheme == "https" && parsed.Host == c.Host
	if !onComputer && !isOwn {
		return false, errRedirect
	}
	if slices.Contains(c.redirects, address) || onComputer && slices.ContainsFunc(c.redirects, func(known string) bool { return sameWithoutPort(known, parsed) }) {
		return onComputer, nil
	}
	return false, errRedirect
}

func isLoopback(host string) bool { return host == "localhost" || host == "127.0.0.1" || host == "::1" }

// sameWithoutPort compares an address of a document with one on the own computer, where a program takes any port that is
// free.
func sameWithoutPort(known string, asked *url.URL) bool {
	parsed, err := url.Parse(known)
	if err != nil {
		return false
	}
	withoutPort := func(u url.URL) string {
		u.Host = u.Hostname()
		return u.String()
	}
	return withoutPort(*parsed) == withoutPort(*asked)
}
