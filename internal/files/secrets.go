package files

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/Sealos/plotgres/internal/config"
)

// secretPlace is where the server finds a secret. A file never has the secret itself.
type secretPlace struct {
	Env  string `json:"env"`
	File string `json:"file"`
}

const (
	// secretPrefix begins the name of each variable that a file can name. Whoever writes a file also chooses the host that gets
	// the password, so with any variable they could send out what is secret to Plotgres itself.
	secretPrefix = "PLOTGRES_SECRET_" //nolint:gosec // The beginning of a name.
	maxSecret    = 200_000
)

var validVariable = regexp.MustCompile(`^` + secretPrefix + `[A-Z0-9_]{1,150}$`)

func (p secretPlace) check(field string) error {
	switch {
	case (p.Env == "") == (p.File == ""):
		return fmt.Errorf("the field %s needs either env or file, which say where the server finds the secret", field)
	case p.Env != "" && !validVariable.MatchString(p.Env):
		return fmt.Errorf("the variable of %s has to begin with %s, and have only capital letters, digits and underscores", field, secretPrefix)
	case p.File != "" && (len(p.File) > 200 || strings.ContainsFunc(p.File, func(c rune) bool { return c < ' ' })):
		return fmt.Errorf("the file of %s has no name that can be used", field)
	}
	return nil
}

func (p secretPlace) String() string {
	if p.Env != "" {
		return "the variable " + p.Env
	}
	return "the file " + p.File
}

// Secrets reads what files name. Directory is empty if there are no files.
type Secrets struct {
	Getenv    func(string) string
	Directory string
}

// errMissingSecret is for a place that has nothing.
var errMissingSecret = errors.New("there is no secret at this place")

func (s Secrets) read(p secretPlace) (config.Secret, error) {
	if p.Env != "" {
		value := s.Getenv(p.Env)
		if value == "" {
			return config.Secret{}, errMissingSecret
		}
		return config.NewSecret([]byte(value)), nil
	}
	if s.Directory == "" {
		return config.Secret{}, errMissingSecret
	}
	// Also a link cannot lead out of the directory.
	file, err := os.OpenInRoot(s.Directory, p.File)
	if err != nil {
		return config.Secret{}, errMissingSecret
	}
	defer func() { _ = file.Close() }()
	if about, err := file.Stat(); err != nil || !about.Mode().IsRegular() {
		return config.Secret{}, errMissingSecret
	}
	content, err := io.ReadAll(io.LimitReader(file, maxSecret))
	value := strings.TrimSuffix(strings.TrimSuffix(string(content), "\n"), "\r") // As most editors end a file.
	if err != nil || value == "" {
		return config.Secret{}, errMissingSecret
	}
	return config.NewSecret([]byte(value)), nil
}
