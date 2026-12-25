package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/files"
)

const filesUsage = `usage: plotgres export [options] DIRECTORY
       plotgres apply [options] DIRECTORY

These commands keep questions, dashboards and settings in files. They talk to the server at PLOTGRES_URL
with the access token in PLOTGRES_TOKEN, or in the file that PLOTGRES_TOKEN_FILE names.

export writes what is in Plotgres into the directory. A file that is there keeps its place.
  --source NAME       a name for these files. Without it, that of the plotgres.yaml in the directory
  --only-managed      leaves out what did not come from these files
  --part PART         only library (questions, dashboards, folders and events), or only
                      administration (connections, groups and users)

apply makes Plotgres like the files. It shows what it would do, and asks before it does it.
  --dry-run           only shows it
  --yes               does it without asking, for a pipeline
  --archive-missing   moves questions and dashboards that are not in the files any more to the archive
  --take-over         also changes what other files manage, which then belongs to these
  --part PART         as above`

// fileCommand is what a person asked for.
type fileCommand struct {
	directory, source, part                     string
	onlyManaged, dryRun, yes, archive, takeOver bool
}

func readFileCommand(name string, args []string) (c fileCommand, err error) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&c.part, "part", "", "")
	if name == "export" {
		flags.StringVar(&c.source, "source", "", "")
		flags.BoolVar(&c.onlyManaged, "only-managed", false, "")
	} else {
		flags.BoolVar(&c.dryRun, "dry-run", false, "")
		flags.BoolVar(&c.yes, "yes", false, "")
		flags.BoolVar(&c.archive, "archive-missing", false, "")
		flags.BoolVar(&c.takeOver, "take-over", false, "")
	}
	// The directory can also come first.
	for len(args) > 0 {
		if err := flags.Parse(args); err != nil {
			return c, errors.New(filesUsage)
		}
		if args = flags.Args(); len(args) > 0 {
			if c.directory != "" {
				return c, errors.New(filesUsage)
			}
			c.directory, args = args[0], args[1:]
		}
	}
	if c.directory == "" {
		return c, errors.New(filesUsage)
	}
	return c, nil
}

// client asks a server.
type client struct {
	origin, token string
	http          *http.Client
}

func newClient(getenv func(string) string) (*client, error) {
	address, err := url.Parse(strings.TrimSuffix(getenv("PLOTGRES_URL"), "/"))
	if err != nil || address.Host == "" || address.Scheme != "https" && address.Scheme != "http" || address.User != nil || address.RawQuery != "" {
		return nil, errors.New("set PLOTGRES_URL to the address where you open Plotgres, such as https://plotgres.example.org")
	}
	token := strings.TrimSpace(getenv("PLOTGRES_TOKEN"))
	if name := getenv("PLOTGRES_TOKEN_FILE"); token == "" && name != "" {
		content, err := os.ReadFile(name) //nolint:gosec // Whoever runs the command names it.
		if err != nil {
			return nil, fmt.Errorf("read PLOTGRES_TOKEN_FILE: %w", err)
		}
		token = strings.TrimSpace(string(content))
	}
	if token == "" {
		return nil, errors.New("set PLOTGRES_TOKEN to an access token. You make one in your account in Plotgres")
	}
	return &client{address.String(), token, &http.Client{
		// The token is only for this server.
		CheckRedirect: func(next *http.Request, _ []*http.Request) error {
			return fmt.Errorf("the server sends the request on to %s. Set PLOTGRES_URL to the address that it ends at", next.URL.Host)
		},
	}}, nil
}

func (c *client) post(ctx context.Context, path string, body, answer any) error {
	sent, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if len(sent) > files.MaxBytes {
		return fmt.Errorf("the files have more than %d megabytes together, which is the limit", files.MaxBytes>>20)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+path, bytes.NewReader(sent))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("ask the server: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusOK {
		if err := json.NewDecoder(response.Body).Decode(answer); err != nil {
			return errors.New("the answer is not one of Plotgres. Is PLOTGRES_URL right, and the server at least of this version?")
		}
		return nil
	}
	var refused struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&refused) != nil || refused.Error.Message == "" {
		return fmt.Errorf("the server answers with status %d", response.StatusCode)
	}
	return errors.New(printable(refused.Error.Message))
}

// printable takes out what could move the cursor of a terminal: names come from other people.
func printable(text string) string {
	return strings.Map(func(c rune) rune {
		if c < ' ' && c != '\n' || c >= 0x7f && c < 0xa0 {
			return -1
		}
		return c
	}, text)
}

// readFiles returns the files below a directory, but not those in hidden ones.
func readFiles(directory string) ([]files.File, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, fmt.Errorf("open the directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	found := []files.File{}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() || path.Ext(name) != ".yaml" && path.Ext(name) != ".yml" {
			return nil
		}
		content, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		if len(found) >= files.MaxFiles {
			return fmt.Errorf("there are more than %d files", files.MaxFiles)
		}
		found = append(found, files.File{Path: name, Content: string(content)})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the files: %w", err)
	}
	return found, nil
}

func exportFiles(ctx context.Context, args []string, getenv func(string) string, output io.Writer) error {
	command, err := readFileCommand("export", args)
	if err != nil {
		return err
	}
	server, err := newClient(getenv)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(command.directory, 0o755); err != nil { //nolint:gosec // It has no secrets.
		return fmt.Errorf("make the directory: %w", err)
	}
	present, err := readFiles(command.directory)
	if err != nil {
		return err
	}
	places, about := map[string]string{}, files.About{}
	for _, f := range present {
		kind, id, read := files.Identify(f)
		if kind == "" {
			continue // It is not one of Plotgres, or is broken. Nothing overwrites it.
		}
		places[kind+" "+id] = f.Path
		if read != nil {
			about = *read
		}
	}
	source := cmp.Or(command.source, about.Source, "plotgres")
	var answer struct {
		Files   []files.Exported `json:"files"`
		LeftOut []string         `json:"left_out"`
	}
	err = server.post(ctx, files.ExportPath, map[string]any{"source": source, "repository": about.Repository, "part": command.part, "only_managed": command.onlyManaged}, &answer)
	if err != nil {
		return err
	}
	changed, err := writeFiles(command.directory, present, places, answer.Files)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(output, "Exported %s into %s. %s changed.\n", counted(len(answer.Files), "file"), command.directory, counted(changed, "file"))
	if len(answer.LeftOut) > 0 {
		_, _ = fmt.Fprintln(output, "\nNot in the files:")
		for _, text := range answer.LeftOut {
			_, _ = fmt.Fprintln(output, "  "+printable(text))
		}
	}
	_, _ = fmt.Fprintln(output, "\nResults, values of pasted lists, secrets, schedules, alerts, reports, public links and embeds are never in files.")
	return nil
}

func counted(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// writeFiles returns how many files are others than before.
func writeFiles(directory string, present []files.File, places map[string]string, exported []files.Exported) (changed int, err error) {
	root, err := os.OpenRoot(directory) // The server decides about names, and cannot leave the directory.
	if err != nil {
		return 0, fmt.Errorf("open the directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	before := map[string]string{}
	for _, f := range present {
		before[f.Path] = f.Content
	}
	taken := map[string]bool{}
	for _, at := range places {
		taken[at] = true
	}
	for _, f := range exported {
		at, known := places[string(f.Kind)+" "+f.ID]
		if !known {
			at = f.Path
			for n := 2; taken[at] || before[at] != ""; n++ {
				at = fmt.Sprintf("%s-%d.yaml", strings.TrimSuffix(f.Path, ".yaml"), n)
			}
			taken[at] = true
		}
		if before[at] == f.Content {
			continue
		}
		if err := root.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return changed, fmt.Errorf("make a directory: %w", err)
		}
		if err := root.WriteFile(at, []byte(f.Content), 0o644); err != nil {
			return changed, fmt.Errorf("write a file: %w", err)
		}
		changed++
	}
	return changed, nil
}

func applyFiles(ctx context.Context, args []string, getenv func(string) string, input io.Reader, output io.Writer) error {
	command, err := readFileCommand("apply", args)
	if err != nil {
		return err
	}
	server, err := newClient(getenv)
	if err != nil {
		return err
	}
	found, err := readFiles(command.directory)
	if err != nil {
		return err
	}
	ask := func(plan string) (files.Report, error) {
		var report files.Report
		err := server.post(ctx, files.ApplyPath, map[string]any{"files": found, "part": command.part, "plan": plan, "archive_missing": command.archive, "take_over": command.takeOver}, &report)
		return report, err
	}
	report, err := ask("")
	if err != nil {
		return err
	}
	changes, problems := report.Print(output, printable)
	switch {
	case problems > 0:
		return fmt.Errorf("%s. Nothing was applied", counted(problems, "problem"))
	case changes == 0:
		_, err = fmt.Fprintln(output, "Everything is like the files already.")
		if command.dryRun || err != nil {
			return err
		}
	case command.dryRun:
		_, err = fmt.Fprintln(output, "This was a dry run. Nothing was applied.")
		return err
	case !command.yes:
		_, _ = fmt.Fprint(output, "Apply this? Type yes: ")
		line, _ := bufio.NewReader(input).ReadString('\n')
		if strings.TrimSpace(line) != "yes" {
			return errors.New("nothing was applied. In a pipeline, use --yes")
		}
	}
	report, err = ask(report.Plan)
	if err != nil {
		return err
	}
	if !report.Applied {
		return errors.New("nothing was applied, because there are problems now. Run the command again")
	}
	if changes > 0 {
		_, err = fmt.Fprintln(output, "Applied.")
	}
	return err
}

// isFileCommand reports whether the arguments begin with one of these commands.
func isFileCommand(args []string) bool {
	return len(args) > 0 && slices.Contains([]string{"export", "apply"}, args[0])
}
