package fleet

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// openTestStore returns a SQLite store, or, when FLEET_TEST_POSTGRES_URL is
// set, a PostgreSQL store in a fresh schema that is dropped afterwards. CI
// runs the suite both ways.
func openTestStore(t *testing.T) *Store {
	t.Helper()
	pgURL := os.Getenv("FLEET_TEST_POSTGRES_URL")
	if pgURL == "" {
		store, err := OpenStore(filepath.Join(t.TempDir(), "fleet.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.Close() })
		return store
	}

	admin, err := sql.Open(DriverPostgres, pgURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("fleet_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE") })

	u, err := url.Parse(pgURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema) // pgx passes unknown params as runtime settings
	u.RawQuery = q.Encode()

	store, err := Open(DatabaseConfig{Driver: DriverPostgres, DSN: u.String()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestRebind(t *testing.T) {
	q := "SELECT a FROM t WHERE x = ? AND (? <= 0 OR y <= ?)"
	if got := rebind(DriverSQLite, q); got != q {
		t.Errorf("sqlite rebind changed query: %q", got)
	}
	want := "SELECT a FROM t WHERE x = $1 AND ($2 <= 0 OR y <= $3)"
	if got := rebind(DriverPostgres, q); got != want {
		t.Errorf("rebind = %q, want %q", got, want)
	}
}

func envFrom(m map[string]string) (func(string) string, []string) {
	var env []string
	for k, v := range m {
		env = append(env, k+"="+v)
	}
	return func(k string) string { return m[k] }, env
}

func TestResolveDatabase(t *testing.T) {
	const economy = "postgresql://fleet:pw@pg.example:5432/fleet?sslmode=require"
	const business = "postgresql://dbadmin:pw@pg.example:5432?sslmode=require"

	cases := []struct {
		name       string
		env        map[string]string
		wantDriver string
		wantDSN    string
		wantSource string
		wantErr    string
	}{
		{name: "default sqlite", env: map[string]string{},
			wantDriver: DriverSQLite, wantDSN: "./data/fleet.db"},
		{name: "sqlite path", env: map[string]string{"FLEET_DB": "/tmp/x.db"},
			wantDriver: DriverSQLite, wantDSN: "/tmp/x.db"},
		{name: "explicit url wins", env: map[string]string{"FLEET_DB_URL": "postgres://a@b/c", "NINE_PGDB_DB_DSN": economy},
			wantDriver: DriverPostgres, wantDSN: "postgres://a@b/c", wantSource: "FLEET_DB_URL"},
		{name: "explicit url must be postgres", env: map[string]string{"FLEET_DB_URL": "mysql://x"},
			wantErr: "postgres://"},
		{name: "economy service auto-detected", env: map[string]string{"NINE_PGDB_DB_DSN": economy},
			wantDriver: DriverPostgres, wantDSN: economy, wantSource: "NINE_PGDB_DB_DSN"},
		{name: "business service gets default db name", env: map[string]string{"NINE_PG_DB_DSN": business},
			wantDriver: DriverPostgres, wantDSN: "postgresql://dbadmin:pw@pg.example:5432/postgres?sslmode=require"},
		{name: "business service with FLEET_DB_NAME", env: map[string]string{"NINE_PG_DB_DSN": business, "FLEET_DB_NAME": "fleet"},
			wantDriver: DriverPostgres, wantDSN: "postgresql://dbadmin:pw@pg.example:5432/fleet?sslmode=require"},
		{name: "FLEET_DB_NAME conflicts with economy db", env: map[string]string{"NINE_PGDB_DB_DSN": economy, "FLEET_DB_NAME": "other"},
			wantErr: "already names database"},
		{name: "two services need a choice", env: map[string]string{"NINE_PGDB_A_DSN": economy, "NINE_PG_B_DSN": business},
			wantErr: "FLEET_DB_SERVICE"},
		{name: "service ref is normalized", env: map[string]string{"NINE_PGDB_A_DSN": economy, "NINE_PG_FLEET_DB_DSN": business, "FLEET_DB_SERVICE": "fleet-db"},
			wantDriver: DriverPostgres, wantSource: "NINE_PG_FLEET_DB_DSN"},
		{name: "named service missing", env: map[string]string{"FLEET_DB_SERVICE": "nope"},
			wantErr: "NINE_PGDB_NOPE_DSN"},
		{name: "non-postgres services ignored", env: map[string]string{"NINE_KVS_CACHE_DSN": "rediss://x"},
			wantDriver: DriverSQLite},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			getenv, environ := envFrom(c.env)
			got, err := ResolveDatabase(getenv, environ)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Driver != c.wantDriver {
				t.Errorf("Driver = %q, want %q", got.Driver, c.wantDriver)
			}
			if c.wantDSN != "" && got.DSN != c.wantDSN {
				t.Errorf("DSN = %q, want %q", got.DSN, c.wantDSN)
			}
			if c.wantSource != "" && got.Source != c.wantSource {
				t.Errorf("Source = %q, want %q", got.Source, c.wantSource)
			}
			if strings.Contains(got.Source, "pw") {
				t.Errorf("Source leaks the DSN: %q", got.Source)
			}
		})
	}
}
