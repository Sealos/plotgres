package files

import (
	"fmt"
	"io"
	"strings"
)

// About is what plotgres.yaml says, for the command.
type About struct{ Source, Repository string }

// Identify returns which item a file has, or nothing if it is not one of Plotgres. For plotgres.yaml, it also returns what that
// says.
func Identify(f File) (kind, id string, about *About) {
	fields, err := parse([]byte(f.Content))
	if err != nil {
		return "", "", nil
	}
	text := func(name string) string { value, _ := fields[name].(string); return value }
	switch kind = text("kind"); Kind(kind) {
	case aboutSource:
		return kind, "", &About{text("source"), text("repository")}
	case User:
		return kind, strings.ToLower(text("email")), nil
	case Folder, Group, Connection, Question, Dashboard, Event:
		return kind, text("id"), nil
	}
	return "", "", nil
}

var signs = map[action]string{create: "+", update: "~", stays: "=", gone: "?", toArchive: "-"}

// Print writes a report for people, and returns how many changes and problems it has. clean makes a text safe to print.
func (r *Report) Print(w io.Writer, clean func(string) string) (changes, problems int) {
	line := func(format string, args ...any) { _, _ = fmt.Fprintln(w, clean(fmt.Sprintf(format, args...))) }
	for _, p := range r.Problems {
		problems++
		line("! %s: %s", p.Path, p.Message)
	}
	count := map[action]int{}
	for _, c := range r.Changes {
		if c.Problem != "" {
			problems++
			line("! %s %q (%s)", c.Kind, c.Name, c.Path)
			line("    %s", c.Problem)
			continue
		}
		count[c.Action]++
		if c.Action == unchanged {
			continue
		}
		if c.Action != stays && c.Action != gone {
			changes++
		}
		text := fmt.Sprintf("%s %s %q (%s)", signs[c.Action], c.Kind, c.Name, c.Path)
		if len(c.Fields) > 0 {
			text += ": " + strings.Join(c.Fields, ", ")
		}
		line("%s", text)
		if c.Action == gone {
			line("    It is not in the files any more. It stays, and is not managed by them.")
		}
		if c.ChangedHere {
			line("    Someone changed it in Plotgres since the last run. This replaces the change. The previous version stays in its history.")
		}
		for _, note := range c.Notes {
			line("    %s", note)
		}
		for _, text := range c.Ends {
			line("    Ends: %s", text)
		}
		for _, text := range c.Outside {
			line("    Outside: %s", text)
		}
	}
	line("%d to make, %d to change, %d to archive, %d as they are.", count[create], count[update], count[toArchive], count[unchanged]+count[stays])
	return changes, problems
}
