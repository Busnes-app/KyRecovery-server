package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Busnes-app/ky-primitives/syncauth"
	"github.com/Busnes-app/kyrecovery-server/internal/audit"
	"github.com/Busnes-app/kyrecovery-server/internal/db"
	"github.com/Busnes-app/kyrecovery-server/internal/server"
)

// failDirectoryWrites makes every directory update fail in the database: when the setup is read
// ("read"), when the person is looked up ("lookup"), inside its transaction ("write"), or only when
// that commits ("commit", a deferred foreign key). It returns the repair.
func failDirectoryWrites(t *testing.T, path, when string) (repair func()) {
	t.Helper()
	conn, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	exec := func(statements ...string) {
		t.Helper()
		for _, q := range statements {
			if _, err := conn.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
	}
	undo := []string{`DROP TRIGGER directory_down`}
	switch when {
	case "read":
		exec(`ALTER TABLE system_settings RENAME TO directory_down`)
		undo = []string{`ALTER TABLE directory_down RENAME TO system_settings`}
	case "lookup":
		exec(`ALTER TABLE system_settings RENAME TO directory_down`,
			`CREATE VIEW system_settings AS SELECT key, CASE WHEN key LIKE 'installer.identity.%' THEN json('{') ELSE value END AS value, updated_at FROM directory_down`)
		undo = []string{`DROP VIEW system_settings`, `ALTER TABLE directory_down RENAME TO system_settings`}
	case "write":
		exec(`CREATE TRIGGER directory_down BEFORE INSERT ON audit_events BEGIN SELECT RAISE(ABORT, 'injected failure'); END`)
	case "commit":
		exec(`CREATE TABLE directory_orphans (key TEXT REFERENCES system_settings(key) DEFERRABLE INITIALLY DEFERRED)`,
			`CREATE TRIGGER directory_down AFTER INSERT ON audit_events BEGIN INSERT INTO directory_orphans VALUES ('nobody'); END`)
		undo = append(undo, `DROP TABLE directory_orphans`)
	}
	return func() {
		t.Helper()
		exec(undo...)
		_ = conn.Close()
	}
}

// A directory delivery the database could not apply is 503 with Retry-After and changes nothing, and
// the same delivery applies once the database works. One that can never apply (an older revision, a
// person who was not assigned) is 422, and a wrong signature 401.
func TestInstallerDirectoryAnswersTemporaryFailuresWith503(t *testing.T) {
	for _, when := range []string{"read", "lookup", "write", "commit"} {
		t.Run(when, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			path := filepath.Join(dir, "directory.db")
			d, err := db.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { d.Close() })
			h, err := server.New(server.Config{Port: 8099, DataDir: dir}, d, audit.NewLedger(d))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(h.Close)
			b := recoveryInstallerBundle(t)
			raw, err := json.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.ApplyInstaller(ctx, raw, false); err != nil {
				t.Fatal(err)
			}
			allowed := func() bool {
				t.Helper()
				g, assigned, err := d.InstallerGrant(ctx, db.InstallerIdentityID(b.SSO.IssuerURL, "owner"))
				if err != nil || !assigned {
					t.Fatalf("grant: %t %v", assigned, err)
				}
				return g.Active
			}
			deliver := func(secret, subject, revision string) *httptest.ResponseRecorder {
				t.Helper()
				body := `{"id":"` + subject + `","active":false,"meta":{"version":"W/\"` + revision + `\""}}`
				headers, err := syncauth.Sign([]byte(secret), time.Now(), "user.updated", "delivery-"+subject+revision, []byte(body))
				if err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest(http.MethodPost, "/api/installer/directory", strings.NewReader(body))
				headers.Apply(r)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}
			const credential = "private-disposable-credential"
			var logs bytes.Buffer
			log.SetOutput(&logs)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })
			repair := failDirectoryWrites(t, path, when)
			w := deliver(credential, "owner", "5")
			if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
				t.Errorf("a removal while the database fails: %d %s, Retry-After %q", w.Code, w.Body, w.Header().Get("Retry-After"))
			}
			if got, want := logs.String(), map[bool]string{true: "setup unreadable", false: "store failed"}[when == "read"]; !strings.Contains(got, "delivery not applied: "+want+"\n") {
				t.Errorf("logged %q, want %q alone", got, want)
			}
			if when != "read" {
				if w := deliver("another-disposable-credential-of-32-bytes", "owner", "5"); w.Code != http.StatusUnauthorized {
					t.Errorf("a wrong signature while the database fails: %d", w.Code)
				}
			}
			repair()
			if !allowed() {
				t.Error("the failed removal changed the access")
			}
			if w := deliver(credential, "owner", "5"); w.Code != http.StatusNoContent || allowed() {
				t.Errorf("the same removal again: %d %s, still allowed %t", w.Code, w.Body, allowed())
			}
			for what, w := range map[string]*httptest.ResponseRecorder{"an older revision": deliver(credential, "owner", "4"), "an unassigned person": deliver(credential, "stranger", "6")} {
				if w.Code != http.StatusUnprocessableEntity {
					t.Errorf("%s: %d %s, want 422", what, w.Code, w.Body)
				}
			}
			if w := deliver("another-disposable-credential-of-32-bytes", "owner", "7"); w.Code != http.StatusUnauthorized {
				t.Errorf("a wrong signature: %d", w.Code)
			}
			// This server's own records, missing or unreadable, refuse nothing: the same removal applies
			// once they are repaired. Nor does a credential it cannot use.
			conn, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			exec := func(q string) {
				t.Helper()
				if _, err := conn.Exec(q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" }
			var last string
			if err := conn.QueryRow(`SELECT key FROM system_settings WHERE key LIKE 'installer.directory.%'`).Scan(&last); err != nil {
				t.Fatal(err)
			}
			revision := 10
			again := func(what string, brokenBy, repairedBy func()) {
				t.Helper()
				revision++
				brokenBy()
				if w := deliver(credential, "owner", strconv.Itoa(revision)); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
					t.Errorf("%s: %d %s, Retry-After %q, want 503", what, w.Code, w.Body, w.Header().Get("Retry-After"))
				}
				repairedBy()
				if w := deliver(credential, "owner", strconv.Itoa(revision)); w.Code != http.StatusNoContent {
					t.Errorf("%s, repaired: %d %s, want the same removal applied", what, w.Code, w.Body)
				}
			}
			for _, record := range []string{"installer.config", "installer.identity." + strings.TrimPrefix(last, "installer.directory."), last} {
				for _, broken := range []string{"{", "{}"} {
					var kept string
					if err := conn.QueryRow(`SELECT value FROM system_settings WHERE key=` + quote(record)).Scan(&kept); err != nil {
						t.Fatal(record, err)
					}
					set := func(v string) func() {
						return func() { exec(`UPDATE system_settings SET value=` + quote(v) + ` WHERE key=` + quote(record)) }
					}
					again(record+" = "+broken, set(broken), set(kept))
				}
			}
			again("no setup", func() { exec(`UPDATE system_settings SET key='kept' WHERE key='installer.config'`) }, func() { exec(`UPDATE system_settings SET key='installer.config' WHERE key='kept'`) })
			// The record that assigns the person is gone while they still have access. Someone never
			// assigned is refused all the same.
			assigned := quote("installer.identity." + strings.TrimPrefix(last, "installer.directory."))
			exec(`UPDATE system_settings SET value=REPLACE(value,'"Active":false','"Active":true') WHERE key=` + assigned)
			if !allowed() {
				t.Fatal("the fixture did not restore access")
			}
			again("no record of the person", func() {
				exec(`UPDATE system_settings SET key='kept' WHERE key=` + assigned)
				if w := deliver(credential, "stranger", "6"); w.Code != http.StatusUnprocessableEntity {
					t.Errorf("an unassigned person: %d %s, want 422", w.Code, w.Body)
				}
			}, func() { exec(`UPDATE system_settings SET key=` + assigned + ` WHERE key='kept'`) })
			if allowed() {
				t.Error("access is back after the record came back and the removal was sent again")
			}
			write := func(v string) func() {
				return func() {
					if err := os.WriteFile(b.SSO.DirectorySecretFile, []byte(v), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			again("a credential too short", write("short"), write(credential))
			again("an empty credential", write(""), write(credential))
		})
	}
}
