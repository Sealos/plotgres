package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// MaxTokenDays is the longest time for which an administrator can allow access tokens.
const MaxTokenDays = 3650

// API is what the environment decides about the public API. What is nil is up to an administrator
// in Plotgres.
type API struct {
	// Tokens is whether there are access tokens, and so an API for programs.
	Tokens *bool
	// TokenMaxDays is after how many days a new token expires at the latest.
	TokenMaxDays *int
	// MCP is whether the MCP server answers. It needs tokens too.
	MCP *bool
	// TokenSignInDays is for how many days after a sign-in the tokens of somebody without a password, or with
	// something from groups, work. 0 is for ever.
	TokenSignInDays *int
	// ApplicationHosts are the hosts whose applications people can connect to the MCP server by signing in. It is
	// nil if the environment does not say it, and can be empty for none.
	ApplicationHosts []string
}

// MaxApplicationHosts is how many of them there can be.
const MaxApplicationHosts = 50

// ErrNoApplicationHost is why ApplicationHost does not accept a value.
var ErrNoApplicationHost = errors.New("each must be the name of a host such as claude.ai, without https://, a path or a *")

var applicationHostForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[1-9][0-9]{0,4})?$`)

// ApplicationHost returns the host of an application as addresses have it: in lower case, and with a port only if it
// is not the usual one. Numbers are no names.
func ApplicationHost(value string) (string, error) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ":443")
	name, _, _ := strings.Cut(host, ":")
	_, err := netip.ParseAddr(name)
	if err == nil || len(name) > 253 || !applicationHostForm.MatchString(host) || !strings.Contains(name, ".") && !IsLocalhost(name) {
		return "", ErrNoApplicationHost
	}
	return host, nil
}

// ApplicationHosts checks a list of them, and leaves out what is there twice.
func ApplicationHosts(values []string) ([]string, error) {
	hosts := []string{}
	for _, value := range values {
		host, err := ApplicationHost(value)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	if len(hosts) > MaxApplicationHosts {
		return nil, fmt.Errorf("there can be at most %d", MaxApplicationHosts)
	}
	return hosts, nil
}

// CanSignInApplications reports whether applications can send people to a public address to sign in: with TLS, or on
// the own machine.
func CanSignInApplications(publicOrigin string) bool {
	parsed, err := url.Parse(publicOrigin)
	return err == nil && (parsed.Scheme == "https" && parsed.Host != "" || parsed.Scheme == "http" && IsLocalhost(parsed.Hostname()))
}

func applicationHosts(getenv func(string) string, publicOrigin string) ([]string, error) {
	const name = "PLOTGRES_MCP_APPLICATION_HOSTS"
	switch value := getenv(name); value {
	case "":
		return nil, nil
	case "none":
		return []string{}, nil
	default:
		hosts, err := ApplicationHosts(strings.Split(value, ","))
		if err != nil {
			return nil, fmt.Errorf("%s must be none, or a comma-separated list of hosts: %w", name, err)
		}
		if !CanSignInApplications(publicOrigin) {
			return nil, fmt.Errorf("%s needs PLOTGRES_PUBLIC_URL with https://", name)
		}
		return hosts, nil
	}
}

func api(getenv func(string) string, publicOrigin string) (a API, err error) {
	if a.ApplicationHosts, err = applicationHosts(getenv, publicOrigin); err != nil {
		return a, err
	}
	if a.Tokens, err = choice(getenv, "PLOTGRES_API_TOKENS"); err != nil {
		return a, err
	}
	if a.MCP, err = choice(getenv, "PLOTGRES_MCP"); err != nil {
		return a, err
	}
	if a.TokenMaxDays, err = chosenDays(getenv, "PLOTGRES_API_TOKEN_MAX_DAYS", 1); err != nil {
		return a, err
	}
	a.TokenSignInDays, err = chosenDays(getenv, "PLOTGRES_API_TOKEN_SIGN_IN_DAYS", 0)
	return a, err
}

// chosenDays reads a number of days that can be left to an administrator.
func chosenDays(getenv func(string) string, name string, least int) (*int, error) {
	value := getenv(name)
	if value == "" {
		return nil, nil
	}
	days, err := strconv.Atoi(value)
	if err != nil || days < least || days > MaxTokenDays {
		return nil, fmt.Errorf("%s must be a whole number from %d to %d, got %q", name, least, MaxTokenDays, value)
	}
	return &days, nil
}

// choice reads a setting that is true, false or left to an administrator.
func choice(getenv func(string) string, name string) (*bool, error) {
	switch value := getenv(name); value {
	case "":
		return nil, nil
	case "true", "false":
		chosen := value == "true"
		return &chosen, nil
	default:
		return nil, fmt.Errorf("%s must be true or false, got %q", name, value)
	}
}
