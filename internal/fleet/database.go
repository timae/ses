package fleet

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Driver names for database/sql.
const (
	DriverSQLite   = "sqlite"
	DriverPostgres = "pgx"
)

// DatabaseConfig says which database the coordinator uses and where the
// setting came from (logged at startup, never the DSN itself).
type DatabaseConfig struct {
	Driver string
	DSN    string
	Source string
}

// Deploio injects, per attached service, NINE_<KIND>_<REF>_DSN where KIND is
// PG (PostgreSQL Business) or PGDB (PostgreSQL Economy) and REF is the
// reference name from --service=<ref>=..., uppercased with non-alphanumerics
// replaced by "_". See docs.nine.ch: deplo-io/configuration/deploio-connecting-to-services.
var (
	pgKinds    = []string{"PGDB", "PG"}
	ninePGDSN  = regexp.MustCompile(`^NINE_(PGDB|PG)_[A-Z0-9_]+_DSN$`)
	nonAlnumRe = regexp.MustCompile(`[^A-Z0-9]`)
)

// ResolveDatabase picks the database from the environment, in order:
//
//  1. FLEET_DB_URL: a postgres:// URL, used as is.
//  2. A PostgreSQL service attached on Deploio (NINE_PG*_<REF>_DSN); with more
//     than one attached, FLEET_DB_SERVICE names the reference to use.
//  3. FLEET_DB: a SQLite file path (default ./data/fleet.db), for local runs.
//
// FLEET_DB_NAME adds a database name to an injected DSN that has none: the
// Business tier DSN points at the server only. Without it, "postgres" is used.
func ResolveDatabase(getenv func(string) string, environ []string) (DatabaseConfig, error) {
	if u := strings.TrimSpace(getenv("FLEET_DB_URL")); u != "" {
		if !isPostgresURL(u) {
			return DatabaseConfig{}, fmt.Errorf("FLEET_DB_URL must be a postgres:// or postgresql:// URL")
		}
		return DatabaseConfig{Driver: DriverPostgres, DSN: u, Source: "FLEET_DB_URL"}, nil
	}

	dsnVar, err := findNineDSN(getenv, environ)
	if err != nil {
		return DatabaseConfig{}, err
	}
	if dsnVar != "" {
		dsn, err := withDatabaseName(getenv(dsnVar), getenv("FLEET_DB_NAME"))
		if err != nil {
			return DatabaseConfig{}, fmt.Errorf("%s: %w", dsnVar, err)
		}
		return DatabaseConfig{Driver: DriverPostgres, DSN: dsn, Source: dsnVar}, nil
	}

	path := getenv("FLEET_DB")
	if path == "" {
		path = "./data/fleet.db"
	}
	return DatabaseConfig{Driver: DriverSQLite, DSN: path, Source: "FLEET_DB (SQLite " + path + ")"}, nil
}

func findNineDSN(getenv func(string) string, environ []string) (string, error) {
	if ref := strings.TrimSpace(getenv("FLEET_DB_SERVICE")); ref != "" {
		name := nonAlnumRe.ReplaceAllString(strings.ToUpper(ref), "_")
		for _, kind := range pgKinds {
			v := "NINE_" + kind + "_" + name + "_DSN"
			if getenv(v) != "" {
				return v, nil
			}
		}
		return "", fmt.Errorf("FLEET_DB_SERVICE=%s is set, but neither NINE_PGDB_%s_DSN nor NINE_PG_%s_DSN exists; is the service attached and the app redeployed?", ref, name, name)
	}

	var found []string
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if ok && v != "" && ninePGDSN.MatchString(k) {
			found = append(found, k)
		}
	}
	sort.Strings(found)
	if len(found) > 1 {
		return "", fmt.Errorf("several PostgreSQL services are attached (%s); set FLEET_DB_SERVICE to the reference name to use", strings.Join(found, ", "))
	}
	if len(found) == 1 {
		return found[0], nil
	}
	return "", nil
}

// withDatabaseName returns dsn with a database path; name wins if given and
// the DSN has none. A DSN that already names a database is left alone.
func withDatabaseName(dsn, name string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("parsing DSN: %v", err) // %v: url errors echo the DSN; keep secrets out of %w chains
	}
	if p := strings.Trim(u.Path, "/"); p != "" {
		if name != "" && name != p {
			return "", fmt.Errorf("FLEET_DB_NAME=%s is set, but the DSN already names database %q", name, p)
		}
		return dsn, nil
	}
	if name == "" {
		name = "postgres"
	}
	u.Path = "/" + name
	return u.String(), nil
}

func isPostgresURL(s string) bool {
	return strings.HasPrefix(s, "postgres://") || strings.HasPrefix(s, "postgresql://")
}

// rebind turns "?" placeholders into "$1", "$2", … for PostgreSQL. Queries in
// this package keep placeholders out of string literals, so a plain scan is enough.
func rebind(driver, q string) string {
	if driver != DriverPostgres || !strings.Contains(q, "?") {
		return q
	}
	var b strings.Builder
	b.Grow(len(q) + 8)
	n := 0
	for i := 0; i < len(q); i++ {
		if q[i] == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
			continue
		}
		b.WriteByte(q[i])
	}
	return b.String()
}
