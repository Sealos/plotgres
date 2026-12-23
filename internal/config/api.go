package config

import (
	"fmt"
	"strconv"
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
}

func api(getenv func(string) string) (a API, err error) {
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
