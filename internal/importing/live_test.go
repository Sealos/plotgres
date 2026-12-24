package importing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/parameters"
)

// recorded are answers by their request. The answer to a POST has the hash of its body in the name.
type recorded struct {
	mu      sync.Mutex
	Answers map[string]json.RawMessage
}

func postKey(path string, body []byte) string {
	sum := sha256.Sum256(body)
	return "POST " + path + " " + hex.EncodeToString(sum[:6])
}

func (r *recorded) answer(key string, target any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	answer, ok := r.Answers[key]
	if !ok {
		return errMissing
	}
	return json.Unmarshal(answer, target)
}

func (r *recorded) get(_ context.Context, path string, target any) error {
	return r.answer(path, target)
}

func (r *recorded) compile(_ context.Context, path string, query, target any) error {
	body, err := json.Marshal(query)
	if err != nil {
		return err
	}
	if err := r.answer(postKey(path, body), target); err != nil {
		return errors.Join(err, errors.New("a query that was not recorded: "+string(body)))
	}
	return nil
}

// recorder keeps what is used of the answers of a product. Everything else, such as names of people, is left out.
type recorder struct {
	*recorded
	next asker
}

func (r *recorder) keep(key string, target any) error {
	encoded, err := json.Marshal(target)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Answers[key] = encoded
	return nil
}

func (r *recorder) get(ctx context.Context, path string, target any) error {
	if err := r.next.get(ctx, path, target); err != nil {
		return err
	}
	return r.keep(path, target)
}

func (r *recorder) compile(ctx context.Context, path string, query, target any) error {
	body, err := json.Marshal(query)
	if err == nil {
		err = r.next.compile(ctx, path, query, target)
	}
	if err != nil {
		return err
	}
	return r.keep(postKey(path, body), target)
}

// TestLive reads the products that run at the addresses in the environment, see make import-examples. With
// PLOTGRES_IMPORT_RECORD it writes the answers to testdata. With PLOTGRES_TEST_DATABASE_URL, it runs what became of the
// questions in the sample database.
func TestLive(t *testing.T) {
	for product, name := range map[Product]string{Metabase: "METABASE", Redash: "REDASH"} {
		address, key := os.Getenv("PLOTGRES_TEST_"+name+"_URL"), os.Getenv("PLOTGRES_TEST_"+name+"_KEY")
		t.Run(product.name(), func(t *testing.T) {
			if address == "" {
				t.Skip("no address")
			}
			from := newSource(product, address, config.NewSecret([]byte(key)), func(ctx context.Context, host string, port uint16) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
			})
			defer from.close()
			record := &recorder{&recorded{Answers: map[string]json.RawMessage{}}, from}
			f, err := readFrom(t.Context(), product, record)
			if err != nil {
				t.Fatal(err)
			}
			if !isTested(product, f.Version) {
				t.Errorf("version %s is not one of those that count as tested", f.Version)
			}
			if name := os.Getenv("PLOTGRES_IMPORT_RECORD"); name != "" {
				encoded, err := json.MarshalIndent(record.Answers, "", " ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile("testdata/"+name+".json", append(encoded, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			runAll(t, f)
		})
	}
}

func runAll(t *testing.T, f *found) {
	address := os.Getenv("PLOTGRES_TEST_DATABASE_URL")
	if address == "" {
		return
	}
	db, err := pgx.Connect(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close(context.WithoutCancel(t.Context())) }()
	for _, q := range f.Questions {
		if q.Why != nil {
			t.Logf("%s: skipped: %s", q.Name, q.Why.Text)
			continue
		}
		q.clean()
		if err := q.draft().Check(); err != nil {
			t.Errorf("%s: %v\n%s", q.Name, err, q.SQL)
			continue
		}
		template, err := parameters.Parse(q.SQL)
		if err != nil {
			t.Fatal(err)
		}
		statements, err := template.Bind(q.Parameters, nil, parameters.Calendar{Today: time.Now(), FirstWeekday: time.Monday})
		if err != nil {
			t.Logf("%s: needs a value: %v", q.Name, err)
			continue
		}
		rows := -1
		for _, statement := range statements {
			result := db.PgConn().ExecParams(t.Context(), statement.SQL, bytesOf(statement.Values), nil, nil, nil).Read()
			if err = result.Err; err == nil {
				rows = len(result.Rows)
				break
			}
		}
		if err != nil {
			t.Errorf("%s: %v\n%s", q.Name, err, q.SQL)
			continue
		}
		t.Logf("%s: %d rows\n%s", q.Name, rows, q.SQL)
	}
}

func bytesOf(values []*string) [][]byte {
	encoded := make([][]byte, len(values))
	for i, value := range values {
		if value != nil {
			encoded[i] = []byte(*value)
		}
	}
	return encoded
}
