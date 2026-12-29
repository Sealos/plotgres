package publicapi

import (
	"cmp"
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

type object = map[string]any

var pathParameter = regexp.MustCompile(`\{([a-z_]+)\}`)

// describe makes the OpenAPI document from the endpoints and the types that they read and write.
func (s *Service) describe() []byte {
	paths, schemas := map[string]object{}, object{}
	for _, e := range s.endpoints() {
		path := strings.TrimPrefix(e.Path, Prefix)
		if paths[path] == nil {
			paths[path] = object{}
		}
		paths[path][strings.ToLower(e.Method)] = e.describe(schemas)
	}
	document := object{
		"openapi": "3.1.0",
		"info": object{
			"title":   "Plotgres",
			"version": "1",
			"description": "The API of Plotgres for programs. This version can get new addresses and fields, so ignore what you do not know. " +
				"Nothing that is here is removed or changes its meaning.",
		},
		"servers":  []object{{"url": s.public.Path() + Prefix}},
		"security": []object{{"token": []string{}}},
		"paths":    paths,
		"components": object{
			"securitySchemes": object{"token": object{"type": "http", "scheme": "bearer",
				"description": "An access token of Plotgres, which begins with plotgres_pat_ or plotgres_svc_. Its scopes: " + server.JoinScopes(server.Scopes, ", ") + "."}},
			"schemas": schemas,
			"responses": object{"Error": object{
				"description": "What went wrong. 401: the token does not work. 403: the token, the role or the access is not enough. 404: it does not exist, or the token may not know about it. " +
					"409: something changed in the meantime. 422: the input is not accepted, or the query failed. 429: too much at once, see Retry-After.",
				"content": object{"application/json": object{"schema": schemaFor(reflect.TypeFor[errorBody](), schemas)}},
			}},
		},
	}
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		panic(err) // It is the same each time, so the tests see it.
	}
	return append(encoded, '\n')
}

func (e endpoint) describe(schemas object) object {
	scopes := "Needs the scope " + server.JoinScopes(e.Scopes, " or ")
	if len(e.Scopes) == len(server.Scopes) {
		scopes = "Needs any scope"
	}
	if len(e.also) > 0 {
		scopes += " and " + server.JoinScopes(e.also, " and ")
	}
	described := object{
		"summary":     e.summary,
		"description": strings.TrimSpace(e.details + " " + scopes + "."),
		"operationId": operationID(e.Method, e.Path),
	}
	parameters := []object{}
	for _, match := range pathParameter.FindAllStringSubmatch(e.Path, -1) {
		parameters = append(parameters, object{"name": match[1], "in": "path", "required": true, "schema": object{"type": "string", "format": "uuid"}})
	}
	for _, q := range e.query {
		parameters = append(parameters, object{"name": q.name, "in": "query", "description": q.doc, "schema": object{"type": q.kind}})
	}
	if len(parameters) > 0 {
		described["parameters"] = parameters
	}
	if e.body != nil {
		described["requestBody"] = object{"required": true, "content": object{"application/json": object{"schema": schemaFor(reflect.TypeOf(e.body), schemas)}}}
	}
	status := cmp.Or(e.status, http.StatusOK)
	answer := object{"description": http.StatusText(status)}
	if e.answer != nil {
		content := object{"application/json": object{"schema": schemaFor(reflect.TypeOf(e.answer), schemas)}}
		if e.csv {
			content["text/csv"] = object{"schema": object{"type": "string"}}
		}
		answer["content"] = content
	}
	described["responses"] = object{strconv.Itoa(status): answer, "default": object{"$ref": "#/components/responses/Error"}}
	return described
}

// operationID is what generated clients call a method, such as post_questions_id_run.
func operationID(method, path string) string {
	name := strings.TrimPrefix(path, Prefix+"/")
	name = strings.NewReplacer("/", "_", "{", "", "}", "", ".", "_").Replace(name)
	return strings.ToLower(method) + "_" + name
}

// InputSchema describes what a tool of the MCP server takes, which is what an address here takes too. It stands for
// itself, because not every client follows references.
func InputSchema(in any) map[string]any { return structSchema(reflect.TypeOf(in), nil) }

// schemaFor describes a type as encoding/json writes it. Structs become components, by their names. Without schemas,
// they are described where they are, as input: what only answers have is left out, and what they always have is optional
// if the tag input says so.
func schemaFor(t reflect.Type, schemas object) object {
	if texts := enums[t]; texts != nil {
		return object{"type": "string", "enum": texts}
	}
	if t == reflect.TypeFor[time.Time]() {
		return object{"type": "string", "format": "date-time"}
	}
	if t == reflect.TypeFor[parameters.Value]() {
		return object{"type": []string{"string", "array", "null"}, "items": object{"type": "string"}}
	}
	switch t.Kind() { //nolint:exhaustive // The rest panics below.
	case reflect.Pointer:
		inner := schemaFor(t.Elem(), schemas)
		if kind, ok := inner["type"].(string); ok && inner["enum"] == nil {
			inner["type"] = []string{kind, "null"}
			return inner
		}
		return object{"anyOf": []object{inner, {"type": "null"}}}
	case reflect.Slice:
		return object{"type": "array", "items": schemaFor(t.Elem(), schemas)}
	case reflect.Map:
		if t.Elem().Kind() == reflect.Interface {
			return object{"type": "object"}
		}
		return object{"type": "object", "additionalProperties": schemaFor(t.Elem(), schemas)}
	case reflect.String:
		return object{"type": "string"}
	case reflect.Bool:
		return object{"type": "boolean"}
	case reflect.Int, reflect.Int64:
		return object{"type": "integer"}
	case reflect.Float64:
		return object{"type": "number"}
	case reflect.Struct:
		if schemas == nil {
			return structSchema(t, nil)
		}
		if schemas[t.Name()] == nil {
			schemas[t.Name()] = object{} // Before its fields, which can have the same type.
			schemas[t.Name()] = structSchema(t, schemas)
		}
		return object{"$ref": "#/components/schemas/" + t.Name()}
	}
	panic("no description for the type " + t.String())
}

func structSchema(t reflect.Type, schemas object) object {
	properties, required := object{}, []string{}
	for _, field := range reflect.VisibleFields(t) {
		if field.Anonymous {
			continue // Its fields are visible too.
		}
		name, options, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			panic("a field without a name in " + t.String())
		}
		described, forInput := object{}, ""
		if schemas == nil {
			forInput = field.Tag.Get("input")
		}
		if forInput == "-" {
			continue
		}
		optional := strings.Contains(options, "omitempty")
		fieldType := field.Type
		if optional && fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem() // It is left out, and not null.
		}
		for key, value := range schemaFor(fieldType, schemas) {
			described[key] = value
		}
		if texts := field.Tag.Get("enum"); texts != "" {
			choices := []any{}
			for text := range strings.SplitSeq(texts, ",") {
				choices = append(choices, text)
			}
			if fieldType.Kind() == reflect.Pointer {
				choices = append(choices, nil)
			}
			described["enum"] = choices
		}
		if doc := field.Tag.Get("doc"); doc != "" {
			described["description"] = doc
		}
		properties[name] = described
		if !optional && forInput != "optional" {
			required = append(required, name)
		}
	}
	slices.Sort(required)
	described := object{"type": "object", "properties": properties}
	if schemas == nil {
		described["additionalProperties"] = false
	}
	if len(required) > 0 {
		described["required"] = required
	}
	return described
}
