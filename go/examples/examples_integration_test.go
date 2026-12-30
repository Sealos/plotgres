//go:build integration

// Package examples has the examples of docs/go.md, each a program of its own.
package examples

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/testdb"
)

// Where every example listens. So they run one after the other.
const origin = "http://localhost:8080"

func TestTheExamples(t *testing.T) {
	for _, name := range []string{"nethttp", "chi", "gin", "echo"} {
		t.Run(name, func(t *testing.T) {
			program := filepath.Join(t.TempDir(), name)
			if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", program, "./"+name).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, output)
			}
			try(t, program, name == "nethttp")
		})
	}
}

// scripts/test-go-package.sh builds one with the package of a release, which has the web app inside.
func TestTheProgramOfARelease(t *testing.T) {
	program := os.Getenv("PLOTGRES_TEST_PROGRAM")
	if program == "" {
		t.Skip("PLOTGRES_TEST_PROGRAM names none")
	}
	page := try(t, program, true)
	script := regexp.MustCompile(`src="(/analytics/assets/[^"]+\.js)"`).FindStringSubmatch(page)
	if script == nil || strings.Contains(page, "missing") {
		t.Fatalf("the page is not that of the web app: %s", page)
	}
}

// try runs a program and signs in. It returns the page of Plotgres, and gets the script that the page names.
func try(t *testing.T, program string, stopsWell bool) (page string) {
	t.Helper()
	command := exec.CommandContext(t.Context(), program)
	command.Env = append(os.Environ(), "PLOTGRES_DATABASE_URL="+testdb.New(t), "PLOTGRES_PUBLIC_URL="+origin+"/analytics",
		"PLOTGRES_ENCRYPTION_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "GIN_MODE=release")
	log, err := command.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	var said strings.Builder // Read it after the end of the program.
	command.Stdout = &said
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	var logged strings.Builder
	tokens, read := make(chan string, 1), make(chan struct{})
	go func() {
		defer close(read)
		for scanner := bufio.NewScanner(log); scanner.Scan(); {
			logged.WriteString(scanner.Text() + "\n")
			var entry struct {
				Token string `json:"setup_token"`
			}
			if json.Unmarshal(scanner.Bytes(), &entry) == nil && entry.Token != "" {
				tokens <- entry.Token
			}
		}
		close(tokens)
	}()
	defer func() {
		_ = command.Process.Kill()
		<-read
		_ = command.Wait()
		if all := said.String() + logged.String(); strings.Contains(all, "made-up-secret") || !strings.Contains(all, "/api/incoming-events/{secret}") {
			t.Errorf("the log has a secret of an address, or not the request: %s", all)
		}
	}()
	var token string
	select {
	case token = <-tokens:
	case <-time.After(time.Minute):
	}
	if token == "" {
		t.Fatal("there is no token for the first administrator")
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	ask := func(method, path, body string) string {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, origin+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Accept", "text/html, */*")
		r.Header.Set("Content-Type", "application/json")
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		content, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode >= 300 {
			t.Fatalf("%s %s: %d %s %v", method, path, response.StatusCode, content, err)
		}
		return string(content)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) { // The token can come before it listens.
		response, err := client.Get(origin + "/hello")
		if err == nil {
			_ = response.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	if own := ask("GET", "/hello", ""); !strings.Contains(own, "Hello from the application") {
		t.Errorf("the application says %q", own)
	}
	page = ask("GET", "/analytics", "") // The address without a slash leads there too.
	if !strings.Contains(page, "<html data-path=\"/analytics\"") {
		t.Errorf("the page is %s", page)
	}
	for _, own := range regexp.MustCompile(`src="(/analytics/[^"]+)"`).FindAllStringSubmatch(page, -1) {
		if script := ask("GET", own[1], ""); strings.Contains(script, "<html") || script == "" {
			t.Errorf("%s is no script", own[1])
		}
	}
	ask("POST", "/analytics/api/setup", `{"token": "`+token+`", "name": "Ada", "email": "ada@example.com", "password": "a made-up password"}`)
	ask("POST", "/analytics/api/session", `{"email": "ada@example.com", "password": "a made-up password"}`)
	if account := ask("GET", "/analytics/api/account", ""); !strings.Contains(account, "ada@example.com") {
		t.Errorf("signed in as %s", account)
	}
	if response, err := client.Post(origin+"/analytics/api/incoming-events/made-up-secret", "application/json", strings.NewReader("{}")); err != nil {
		t.Error(err)
	} else {
		_ = response.Body.Close()
	}
	if stopsWell {
		if err := command.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		select {
		case <-read:
		case <-time.After(20 * time.Second):
			t.Fatal("the program does not end")
		}
		if err := command.Wait(); err != nil {
			t.Errorf("the program ends with %v", err)
		}
	}
	return page
}
