package saml

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/crewjam/saml"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/signin"
)

const (
	// issuerPrefix keeps the people of SAML apart from those of OpenID Connect. Keycloak has
	// the same name for both, and an identifier of one could be that of someone else in the
	// other.
	issuerPrefix = "saml:"

	maxMetadata = 1 << 20

	// metadataLifetime is how long metadata is used before it is read again. A certificate
	// that the provider withdrew is refused after this time, if the provider can be reached.
	metadataLifetime = time.Hour
	// refreshInterval is how often it is looked at whether that is due.
	refreshInterval = time.Minute
	// longestUse is how long metadata is used if it cannot be read again.
	longestUse = 24 * time.Hour
	// retryDelay keeps strangers from making the server ask for metadata all the time.
	retryDelay = 30 * time.Second
	// firstRetryDelay is the same as long as nobody can sign in anyway.
	firstRetryDelay = 5 * time.Second

	minRSABits = 2048
)

// metadata is what the provider says about itself.
type metadata struct {
	entity *saml.EntityDescriptor
	// signInURL is where people sign in.
	signInURL string
	read      time.Time
	// until is when the provider says that this ends, or zero.
	until time.Time
}

func (m *metadata) usable(now time.Time) bool {
	return m != nil && now.Before(m.read.Add(longestUse)) && m.expired(now) == nil
}

// expired returns an error if the provider says that the metadata is not valid any more.
func (m *metadata) expired(now time.Time) error {
	if m.until.IsZero() || now.Before(m.until) {
		return nil
	}
	return fmt.Errorf("the metadata of the provider was valid only until %s", m.until.UTC().Format(time.RFC3339))
}

// source reads metadata and keeps it.
type source struct {
	config *config.SAMLProvider
	logger *slog.Logger
	client *http.Client
	// issuers is for an address only. A file is always there.
	issuers issuers

	// issuer is what the provider is called, or was called last. It is nil if that was never
	// known.
	issuer atomic.Pointer[string]

	turn chan struct{} // held while asking the provider
	kept string        // the issuer that is stored. Whoever has the turn can use it.

	mu    sync.Mutex // guards the fields below, and is never held while waiting
	known *metadata  // can have expired
	err   error
	asked time.Time
	// reported is why nobody can sign in, as the log has it, or empty.
	reported string
}

// get returns the metadata of the provider. With renew, something was signed with a
// certificate that is not in what is known, which can be a new one. Otherwise it waits for
// the provider only if there is nothing to use.
func (s *source) get(ctx context.Context, renew bool) (*metadata, error) {
	if known, _ := s.current(); known != nil && !renew {
		return known, nil
	}
	if err := s.ask(ctx, func(known *metadata) bool { return renew || known == nil }); err != nil {
		return nil, err
	}
	known, err := s.current()
	if known != nil {
		return known, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, errors.New("the metadata of the provider has expired")
}

// problem says why nobody can sign in, for administrators. It is empty if there is nothing.
func (s *source) problem() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	switch {
	case s.known.usable(now):
		return ""
	case s.known != nil && s.known.expired(now) != nil:
		return fmt.Sprintf("Nobody can sign in with this provider, because its metadata was valid only until %s. "+
			"Plotgres needs new metadata of the provider.", s.known.until.UTC().Format("2006-01-02 15:04 UTC"))
	default:
		return "Nobody can sign in with this provider, because its metadata cannot be read. The server log says why."
	}
}

// recall finds out what the provider was called last, before it is asked.
func (s *source) recall(ctx context.Context) error {
	if s.config.MetadataURL == "" || s.issuer.Load() != nil {
		return nil
	}
	issuer, err := s.issuers.recall(ctx, s.config.MetadataURL)
	if err == nil && issuer != "" {
		s.issuer.CompareAndSwap(nil, &issuer)
	}
	return err
}

// refresh reads metadata that is missing or older than its lifetime.
func (s *source) refresh(ctx context.Context) {
	if err := s.recall(ctx); err != nil && ctx.Err() == nil {
		s.logger.LogAttrs(ctx, slog.LevelError, "the last name of the provider is unknown", slog.String("provider", config.SAML), slog.String("error", err.Error()))
	}
	_ = s.ask(ctx, func(known *metadata) bool {
		return known == nil || !time.Now().Before(known.read.Add(metadataLifetime))
	})
}

// current returns what can be used now, or nil, and why it could not be read last.
func (s *source) current() (*metadata, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.known.usable(time.Now()) {
		return s.known, s.err
	}
	return nil, s.err
}

// ask reads the metadata if it is due, unless that was just done. It returns an error only
// if ctx ends.
func (s *source) ask(ctx context.Context, due func(known *metadata) bool) error {
	select {
	case s.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.turn }()
	usable, _ := s.current()
	s.mu.Lock()
	previous, now, delay := s.known, time.Now(), retryDelay
	if usable == nil {
		delay = firstRetryDelay
	}
	if !due(usable) || now.Before(s.asked.Add(delay)) {
		s.mu.Unlock()
		return nil
	}
	s.asked = now
	s.mu.Unlock()

	// Whoever waits for the same answer must not lose it because the first one left.
	found, err := s.read(context.WithoutCancel(ctx))
	// People are known by the name of the provider. Another one would make everyone new.
	if err == nil && previous != nil && found.entity.EntityID != previous.entity.EntityID {
		err = fmt.Errorf("the metadata has another entity ID now, %q in place of %q. Restart Plotgres if this is right", found.entity.EntityID, previous.entity.EntityID)
	}
	s.took(ctx, found, err)
	if issuer := s.issuer.Load(); err == nil && s.config.MetadataURL != "" && s.kept != *issuer {
		if err := s.issuers.keep(context.WithoutCancel(ctx), s.config.MetadataURL, *issuer); err != nil {
			s.logger.LogAttrs(ctx, slog.LevelError, "the name of the provider could not be stored", slog.String("provider", config.SAML), slog.String("error", err.Error()))
		} else {
			s.kept = *issuer
		}
	}
	return nil
}

// took keeps what was read, or why it could not be. Metadata that has expired still says
// what the provider is called, but it does not replace any that can be used.
func (s *source) took(ctx context.Context, found *metadata, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	last := s.known.usable(now)
	if err == nil {
		err = found.expired(now)
		if err == nil || !last {
			s.known = found
			issuer := issuerPrefix + found.entity.EntityID
			s.issuer.Store(&issuer)
		}
	}
	s.err = err
	attrs := []slog.Attr{slog.String("provider", config.SAML)}
	if err != nil {
		attrs = append(attrs, slog.String("error", signin.Why(err)))
	}
	switch {
	case err == nil:
		s.reported = ""
	case last:
		s.logger.LogAttrs(ctx, slog.LevelWarn, "metadata of the provider could not be read again, so the last one is used", attrs...)
	case s.reported != err.Error(): // It is tried again every minute.
		s.reported = err.Error()
		s.logger.LogAttrs(ctx, slog.LevelError, "nobody can sign in with SAML, because the metadata of the provider cannot be used", attrs...)
	}
}

func (s *source) read(ctx context.Context) (*metadata, error) {
	document, err := s.fetch(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the metadata of the provider: %w", err)
	}
	// A local file can name a provider on the own machine, for tests.
	from := s.config.MetadataURL
	if from == "" {
		from = "http://localhost"
	}
	m, err := parseMetadata(document, from)
	if err != nil {
		return nil, fmt.Errorf("read the metadata of the provider: %w", err)
	}
	m.read = time.Now()
	return m, nil
}

func (s *source) fetch(ctx context.Context) ([]byte, error) {
	if s.config.MetadataFile != "" {
		file, err := os.Open(s.config.MetadataFile)
		if pathErr := new(fs.PathError); errors.As(err, &pathErr) {
			return nil, fmt.Errorf("the file named by PLOTGRES_SAML_METADATA_FILE: %w", pathErr.Err)
		}
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return io.ReadAll(io.LimitReader(file, maxMetadata+1))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.config.MetadataURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/samlmetadata+xml, application/xml, text/xml")
	response, err := s.client.Do(request)
	if err != nil {
		if failed := new(url.Error); errors.As(err, &failed) {
			err = failed.Err // Without the address, which is in the settings.
		}
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the address answers with status %d", response.StatusCode)
	}
	return io.ReadAll(response.Body)
}

// parseMetadata returns the one provider that a document describes. from is where it is from.
// The metadata can have expired.
func parseMetadata(document []byte, from string) (*metadata, error) {
	if len(document) > maxMetadata {
		return nil, fmt.Errorf("it has more than %d MiB", maxMetadata>>20)
	}
	if bytes.Contains(document, []byte("<!DOCTYPE")) || bytes.Contains(document, []byte("<!ENTITY")) {
		return nil, errors.New("it has a DTD, so it is not metadata. It can be a page for people")
	}
	document = bytes.TrimSpace(bytes.TrimPrefix(document, []byte("\xef\xbb\xbf"))) // Entra ID sends a byte order mark.
	err := walk(document, func(path []xml.Name, element xml.StartElement) error {
		switch {
		case len(path) > 1 || element.Name == xml.Name{Space: metadataNamespace, Local: "EntityDescriptor"}:
			return nil
		case element.Name.Local == "EntitiesDescriptor":
			return errors.New("it describes several providers. Give Plotgres the metadata of one")
		default:
			return errors.New("it is not metadata of SAML 2.0. The address or the file is a wrong one")
		}
	})
	if err != nil {
		return nil, err
	}
	entity := &saml.EntityDescriptor{}
	if err := xml.Unmarshal(document, entity); err != nil {
		return nil, fmt.Errorf("it cannot be understood: %w", err)
	}
	if entity.EntityID == "" || len(entity.EntityID) > 900 {
		return nil, errors.New("it has no usable entity ID")
	}
	var roles []saml.IDPSSODescriptor
	for _, role := range entity.IDPSSODescriptors {
		if strings.Contains(role.ProtocolSupportEnumeration, protocolNamespace) {
			roles = append(roles, role)
		}
	}
	if len(roles) != 1 {
		return nil, fmt.Errorf("it has %d descriptions of an identity provider with SAML 2.0, and not one. It can be the metadata of an application", len(roles))
	}
	role := &roles[0]
	var signInURL string
	for _, service := range role.SingleSignOnServices {
		if service.Binding == saml.HTTPRedirectBinding && signInURL == "" {
			signInURL = service.Location
		}
	}
	if signInURL == "" {
		return nil, errors.New("it has no address to sign in with the binding HTTP-Redirect")
	}
	// The browser goes there, so it could otherwise be a script.
	if err := signin.CheckAddress(signInURL, from); err != nil {
		return nil, err
	}
	keys, err := signingKeys(role.KeyDescriptors)
	if err != nil {
		return nil, err
	}
	role.KeyDescriptors = keys
	entity.IDPSSODescriptors = roles
	m := &metadata{entity: entity, signInURL: signInURL, until: entity.ValidUntil}
	if end := role.ValidUntil; end != nil && !end.IsZero() && (m.until.IsZero() || end.Before(m.until)) {
		m.until = *end
	}
	return m, nil
}

// signingKeys returns the keys that may sign. There are several while the provider changes
// its certificate.
func signingKeys(described []saml.KeyDescriptor) ([]saml.KeyDescriptor, error) {
	var (
		usable []saml.KeyDescriptor
		unfit  error
	)
	for _, key := range described {
		if key.Use != "" && key.Use != "signing" {
			continue
		}
		for _, encoded := range key.KeyInfo.X509Data.X509Certificates {
			der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(encoded.Data), ""))
			if err != nil {
				return nil, errors.New("it has a certificate that is not valid")
			}
			certificate, err := x509.ParseCertificate(der)
			if err != nil {
				return nil, fmt.Errorf("it has a certificate that is not valid: %w", err)
			}
			public, isRSA := certificate.PublicKey.(*rsa.PublicKey)
			if !isRSA {
				unfit = errors.New("the key of its certificate is not RSA, which is the only kind that is supported")
				continue
			}
			if public.N.BitLen() < minRSABits {
				unfit = fmt.Errorf("the key of its certificate has %d bits, and at least %d are needed", public.N.BitLen(), minRSABits)
				continue
			}
			usable = append(usable, saml.KeyDescriptor{Use: "signing", KeyInfo: saml.KeyInfo{X509Data: saml.X509Data{
				X509Certificates: []saml.X509Certificate{{Data: base64.StdEncoding.EncodeToString(der)}},
			}}})
		}
	}
	if len(usable) == 0 {
		if unfit != nil {
			return nil, unfit
		}
		return nil, errors.New("it has no certificate for signatures")
	}
	return usable, nil
}
