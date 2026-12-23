package parameters

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Sealos/plotgres/internal/server"
)

const (
	maxNameLength  = 63
	maxValueLength = 10_000
)

// Type is what the value of a parameter must look like. PostgreSQL still infers
// the type it uses from the SQL.
type Type string

// The values are the ones stored in the metadata database.
const (
	Text      Type = "text"
	Integer   Type = "integer"
	Number    Type = "number"
	Boolean   Type = "boolean"
	Date      Type = "date"
	Timestamp Type = "timestamp"
	UUID      Type = "uuid"
	// There is also Period, which has two values in SQL.
)

// Parameter is the declaration of a placeholder.
type Parameter struct {
	Name         string  `json:"name"`
	Label        string  `json:"label"`
	Type         Type    `json:"type"`
	DefaultValue *string `json:"default_value"`
	// Required parameters cannot be NULL.
	Required bool `json:"required"`
}

// Values are what a person entered by name, in PostgreSQL's text format. nil is
// NULL. A parameter that is absent has its default.
type Values map[string]*string

var (
	validName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	validInteger = regexp.MustCompile(`^[+-]?[0-9]+$`)
	validNumber  = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
	validTime    = regexp.MustCompile(`^(\d{4}-\d\d-\d\d)[T ](([01]\d|2[0-3]):[0-5]\d(:[0-5]\d(\.\d{1,6})?)?)(Z|[+-](0\d|1[0-5])(:?[0-5]\d)?)?$`)
)

// valid reports whether value has the form of the type. Everything it accepts
// means the same with any setting of the server.
func (t Type) valid(value string) bool {
	switch t {
	case Text:
		return true
	case Integer:
		return validInteger.MatchString(value)
	case Number:
		return validNumber.MatchString(value)
	case Boolean:
		return value == "true" || value == "false"
	case Date:
		return validDate(value)
	case Timestamp:
		match := validTime.FindStringSubmatch(value)
		return match != nil && validDate(match[1])
	case UUID:
		var id pgtype.UUID
		// Scan does not look at the separators.
		return id.Scan(value) == nil && strings.EqualFold(id.String(), value)
	case Period:
		_, ok := readPeriod(value)
		return ok
	}
	return false
}

func validDate(value string) bool {
	date, err := time.Parse(time.DateOnly, value)
	return err == nil && date.Year() > 0 // PostgreSQL has no year 0.
}

var expected = map[Type]string{
	Integer: "a whole number", Number: "a number", Boolean: "true or false", Date: "a date such as 2026-01-31",
	Timestamp: "a date and time such as 2026-01-31 09:30", UUID: "a UUID",
	Period: "a period such as last-7-days or 2026-01-01..2026-01-31",
}

// ValidName reports whether a parameter can have this name.
func ValidName(name string) bool { return len(name) <= maxNameLength && validName.MatchString(name) }

// Valid reports whether there is such a type.
func (t Type) Valid() bool { return t == Text || expected[t] != "" }

// CheckValue reports what is wrong with a value of this parameter.
func (p Parameter) CheckValue(value string) error { return p.checkValue(value) }

func (p Parameter) checkValue(value string) error {
	if err := server.CheckText("parameter_value", value, 0, maxValueLength); err != nil {
		return err
	}
	if !p.Type.valid(value) {
		return server.Invalid("invalid_parameter_value", fmt.Sprintf("The value of %s must be %s.", p.Name, expected[p.Type]))
	}
	return nil
}

// Check validates the declarations for a template. Declaring one that the SQL
// does not use is fine: it may be in a part that is commented out.
func (t Template) Check(declared []Parameter) error {
	if len(declared) > maxCount {
		return server.Invalid("invalid_parameters", fmt.Sprintf("There can be at most %d parameters.", maxCount))
	}
	types, defaults, defaultBytes := map[string]Type{}, Values{}, 0
	for _, p := range declared {
		switch {
		case !ValidName(p.Name):
			return server.Invalid("invalid_parameters", "The name of a parameter must have at most 63 letters, digits and underscores, and not start with a digit.")
		case types[p.Name] != "":
			return server.Invalid("invalid_parameters", fmt.Sprintf("The parameter %s is declared twice.", p.Name))
		case !p.Type.Valid():
			return server.Invalid("invalid_parameters", fmt.Sprintf("The parameter %s has an unknown type.", p.Name))
		}
		types[p.Name] = p.Type
		if err := server.CheckLine("parameter_label", p.Label, 0, 200); err != nil {
			return err
		}
		if p.DefaultValue != nil {
			if err := p.checkValue(*p.DefaultValue); err != nil {
				return err
			}
			defaults[p.Name] = p.DefaultValue
			defaultBytes += len(*p.DefaultValue)
		}
	}
	for _, name := range t.Names {
		if types[name] == "" {
			return server.Invalid("undeclared_parameter", fmt.Sprintf("The SQL uses {{%s}}, which is not declared as a parameter.", name))
		}
	}
	for _, p := range t.places {
		switch isPeriod := types[p.name] == Period; {
		case isPeriod && p.side == "":
			return server.Invalid("invalid_parameters", fmt.Sprintf("%[1]s is a period, which has two sides. Write column >= {{%[1]s.start}} AND column < {{%[1]s.end}}.", p.name))
		case !isPeriod && p.side != "":
			return server.Invalid("invalid_parameters", fmt.Sprintf("The SQL uses {{%s}}, but %s is no period. Change its type, or write {{%[2]s}}.", p.key(), p.name))
		}
	}
	if defaultBytes > maxDefaultBytes {
		return server.Invalid("invalid_parameters", fmt.Sprintf("The default values of all parameters can have at most %d bytes together.", maxDefaultBytes))
	}
	return t.checkSize(defaults)
}

// Used returns the declarations of the parameters that the SQL uses, see Check.
func (t Template) Used(declared []Parameter) []Parameter {
	used := []Parameter{}
	for _, p := range declared {
		if slices.Contains(t.Names, p.Name) {
			used = append(used, p)
		}
	}
	return used
}

// Bind returns the statements to try, in this order. The template must have been
// checked with the same declarations. An optional part is there only if each of its
// parameters has a value.
//
// In the first one, each place has its own number, because PostgreSQL infers one
// type for each number, and the places can need different ones. If a name appears
// more than once, there is a second one that gives it the same number everywhere.
// Only then can PostgreSQL tell that two expressions are equal, as it must in
// SELECT date_trunc({{unit}}, day) ... GROUP BY date_trunc({{unit}}, day).
//
// The calendar decides what periods mean. It can be empty if there are none, see HasPeriods.
func (t Template) Bind(declared []Parameter, values Values, calendar Calendar) ([]Statement, error) {
	resolved, err := Resolve(declared, values)
	if err != nil {
		return nil, err
	}
	resolved = withBounds(declared, resolved, calendar)
	if err := t.checkSize(resolved); err != nil {
		return nil, err
	}
	separate, shared := t.statement(resolved, false), t.statement(resolved, true)
	if len(separate.Values) == len(shared.Values) {
		return []Statement{separate}, nil
	}
	return []Statement{separate, shared}, nil
}

// withBounds adds the two sides of each period.
func withBounds(declared []Parameter, values Values, calendar Calendar) Values {
	periods := PeriodsIn(declared, values, calendar)
	if len(periods) == 0 {
		return values
	}
	values = maps.Clone(values)
	for name, bounds := range periods {
		values[place{name: name, side: sideStart}.key()], values[place{name: name, side: sideEnd}.key()] = &bounds.Start, &bounds.End
	}
	return values
}

// Resolve validates the values and adds the defaults. The result has every declared
// parameter, with nil for those without a value.
func Resolve(declared []Parameter, values Values) (Values, error) {
	resolved := make(Values, len(declared))
	for _, p := range declared {
		value, given := values[p.Name]
		if !given {
			value = p.DefaultValue
		}
		switch {
		case value != nil:
			if err := p.checkValue(*value); err != nil {
				return nil, err
			}
		case p.Required:
			return nil, server.Invalid("parameter_required", fmt.Sprintf("Enter a value for %s.", p.Name))
		}
		resolved[p.Name] = value
	}
	for name := range values {
		if _, known := resolved[name]; !known {
			unknown := strings.ToValidUTF8(name[:min(len(name), maxNameLength)], "")
			return nil, server.Invalid("unknown_parameter", fmt.Sprintf("There is no parameter named %q.", unknown))
		}
	}
	return resolved, nil
}
