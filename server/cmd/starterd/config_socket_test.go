package main

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestProductionFixedUnixSocketTransport(t *testing.T) {
	const dsn = "postgres://app:private@/business?host=%2Frun%2Fstarter%2Fpostgresql&sslmode=disable"
	read := func(database, origin string) (runtimeConfig, error) {
		env := map[string]string{"STARTER_PUBLIC_URL": origin, "STARTER_DATABASE_DSN": database, "STARTER_OBSERVE_TOKEN": strings.Repeat("o", 40)}
		return readConfig(func(key string) string { return env[key] })
	}
	r, err := read(dsn, "https://control.example.com")
	if err != nil {
		t.Fatal(err)
	}
	actual, err := pgx.ParseConfig(r.DSN)
	if err != nil {
		t.Fatal("driver refused accepted socket DSN")
	}
	if actual.Host != postgresSocketDirectory || actual.TLSConfig != nil || len(actual.Fallbacks) != 0 || actual.Database != "business" || actual.User != "app" || actual.ConnectTimeout.Seconds() != 5 {
		t.Fatal("socket URL did not select the single fixed Unix transport")
	}
	if !r.Server.System.DisableAutoMigrate || !r.Server.Starter.HeaderOnly || r.Server.Starter.Environment != "production" {
		t.Fatal("local socket changed authentication or startup profile")
	}
	for _, bad := range []string{
		strings.Replace(dsn, "@/", "@localhost/", 1),
		strings.Replace(dsn, "@/", "@db.example/", 1),
		strings.Replace(dsn, "postgresql", "postgresql%2F..%2Fother", 1),
		strings.Replace(dsn, "%2Frun%2Fstarter%2Fpostgresql", "%2Ftmp", 1),
		strings.Replace(dsn, "%2Frun%2Fstarter%2Fpostgresql", "%2Frun%2Fstarter%2Fpostgresql%2F", 1),
		strings.Replace(dsn, "disable", "verify-full", 1),
		dsn + "&host=127.0.0.1", dsn + "&hostaddr=127.0.0.1", dsn + "&port=5433",
		dsn + "&sslrootcert=/tmp/root.crt", dsn + "&sslcert=/tmp/client.crt", dsn + "&service=other",
		dsn + ";extra", dsn + "&x=%zz", "postgres://app:private@/business?sslmode=disable",
	} {
		if _, e := read(bad, "https://control.example.com"); e == nil {
			t.Fatal("accepted malformed or redirected local socket transport")
		} else if strings.Contains(e.Error(), "private") {
			t.Fatal("database validation disclosed credentials")
		}
	}
	if _, err = read(dsn, "http://control.example.com"); err == nil {
		t.Fatal("socket transport relaxed public HTTPS requirement")
	}
}
