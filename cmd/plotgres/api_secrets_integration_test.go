//go:build integration

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

// newClientPair returns a certificate that signs itself, and its key.
func newClientPair(t *testing.T) (certificate, key string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "reader"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	made, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: made})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded}))
}

func TestClientKeyRules(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	certificate, key := newClientPair(t)
	otherCertificate, otherKey := newClientPair(t)
	settings := with(a.settings, "tls_mode", "require", "client_certificate", certificate, "client_key", key)

	a.admin.send("POST", "/api/connections", with(settings, "client_key", nil)).wantError(http.StatusUnprocessableEntity, "client_key_required")
	a.admin.send("POST", "/api/connections", with(settings, "client_key", otherKey)).wantError(http.StatusUnprocessableEntity, "invalid_connection")
	a.admin.send("POST", "/api/connections", with(settings, "tls_mode", "disable")).wantError(http.StatusUnprocessableEntity, "invalid_connection")
	created := a.admin.send("POST", "/api/connections", settings).want(http.StatusCreated)
	id := created.id()
	path := "/api/connections/" + id
	shown := a.admin.send("GET", path, nil).want(http.StatusOK)
	if body := shown.decode(); body["client_certificate"] != certificate || body["client_certificate_expires_at"] == nil {
		t.Errorf("shown: %v", body)
	}
	secretPart := strings.Split(key, "\n")[1]
	for name, text := range map[string]string{"creating": created.body, "reading": shown.body, "the log": a.logs.String()} {
		if strings.Contains(text, secretPart) || strings.Contains(text, "client_key\"") {
			t.Errorf("%s shows the key", name)
		}
	}
	stored := func() []byte {
		return scan[[]byte](t, a.metadata, "SELECT client_key_ciphertext FROM plotgres.connections WHERE id = $1", id)
	}
	first := stored()
	if len(first) == 0 || bytes.Contains(first, []byte(secretPart)) {
		t.Error("the key is not stored encrypted")
	}

	keep := func(changes ...any) object { return with(with(settings, "client_key", nil), changes...) }
	for name, changed := range map[string]object{
		"host": keep("host", "127.0.0.2"), "user": keep("username", "other"), "certificate": keep("client_certificate", otherCertificate),
	} {
		a.admin.send("PUT", path, changed).wantError(http.StatusUnprocessableEntity, "client_key_required")
		a.admin.send("POST", path+"/test", changed).wantError(http.StatusUnprocessableEntity, "client_key_required")
		if t.Failed() {
			t.Fatalf("after changing the %s", name)
		}
	}
	// The rest can change. The test server has no TLS, which is found only with a key that could be read.
	a.admin.send("PUT", path, keep("name", "Renamed")).want(http.StatusOK)
	a.admin.send("POST", path+"/test", object{}).wantError(http.StatusUnprocessableEntity, "data_server_tls")

	// Nobody who can write to the metadata can use the key with another certificate or elsewhere.
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.connections SET client_certificate = $2 WHERE id = $1", id, otherCertificate); err != nil {
		t.Fatal(err)
	}
	a.admin.send("POST", path+"/test", object{}).wantError(http.StatusConflict, "client_key_unreadable")
	a.admin.send("PUT", path, with(settings, "client_certificate", otherCertificate, "client_key", otherKey)).want(http.StatusOK)

	a.admin.send("PUT", path, with(a.settings, "tls_mode", "disable")).want(http.StatusOK)
	if stored() != nil {
		t.Error("the key stayed without its certificate")
	}
	a.admin.value(id, "SELECT 1")
}
