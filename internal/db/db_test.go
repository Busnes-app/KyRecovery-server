package db_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Busnes-app/kyrecovery-server/internal/db"
)

func TestDatabaseOperations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer database.Close()

	// 1. Insert & Retrieve Capsule
	capRec := db.CapsuleRecord{
		ID:          "cap-001",
		ServiceName: "kysignon",
		FilePath:    "/tmp/cap-001.kycap",
		SizeBytes:   4096,
		PayloadHash: "abc123hash",
		Threshold:   2,
		TotalShares: 3,
		Status:      "active",
		CreatedAt:   time.Now().UTC(),
	}
	if err := database.InsertCapsule(ctx, capRec); err != nil {
		t.Fatalf("InsertCapsule failed: %v", err)
	}

	retrieved, err := database.GetCapsule(ctx, "cap-001")
	if err != nil || retrieved == nil {
		t.Fatalf("GetCapsule failed: %v", err)
	}
	if retrieved.ServiceName != "kysignon" {
		t.Fatalf("service name mismatch: %s", retrieved.ServiceName)
	}

	// 2. Insert & List Custodians
	custodian := db.CustodianRecord{
		ID:          "cust-001",
		Name:        "Alice Security",
		Email:       "alice@example.com",
		Fingerprint: "SHA256:fingerprint001",
		CreatedAt:   time.Now().UTC(),
	}
	if err := database.InsertCustodian(ctx, custodian); err != nil {
		t.Fatalf("InsertCustodian failed: %v", err)
	}
	custodians, err := database.ListCustodians(ctx)
	if err != nil || len(custodians) != 1 {
		t.Fatalf("ListCustodians failed: %v, count=%d", err, len(custodians))
	}
}

// InsertCapsule must classify a primary-key collision as ErrCapsuleExists so callers
// can distinguish "already stored" from any other insert failure.
func TestInsertCapsuleReportsDuplicateID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer database.Close()

	rec := db.CapsuleRecord{
		ID: "cap-dup", ServiceName: "kysignon", FilePath: "/tmp/cap-dup.kycap",
		SizeBytes: 1, PayloadHash: "h", Threshold: 2, TotalShares: 3,
		Status: "active", CreatedAt: time.Now().UTC(),
	}
	if err := database.InsertCapsule(ctx, rec); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if err := database.InsertCapsule(ctx, rec); err != db.ErrCapsuleExists {
		t.Fatalf("second insert: got %v, want ErrCapsuleExists", err)
	}
}

// publishCapsule's rollback runs DeleteCapsule on context.WithoutCancel(ctx) so a client
// that disconnects mid-request cannot leave a row with no file. Confirms the mechanism this
// depends on: the sqlite driver fails a query against an already-canceled context, and
// context.WithoutCancel is what lets the rollback still run.
func TestDeleteCapsuleSurvivesACanceledContext(t *testing.T) {
	t.Parallel()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer database.Close()

	rec := db.CapsuleRecord{
		ID: "cap-cancel", ServiceName: "kysignon", FilePath: "/tmp/cap-cancel.kycap",
		SizeBytes: 1, PayloadHash: "h", Threshold: 2, TotalShares: 3,
		Status: "active", CreatedAt: time.Now().UTC(),
	}
	if err := database.InsertCapsule(context.Background(), rec); err != nil {
		t.Fatalf("insert: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := database.DeleteCapsule(ctx, rec.ID); err == nil {
		t.Fatal("expected the canceled context itself to fail the query")
	}
	if err := database.DeleteCapsule(context.WithoutCancel(ctx), rec.ID); err != nil {
		t.Fatalf("DeleteCapsule on context.WithoutCancel: %v", err)
	}
	if got, err := database.GetCapsule(context.Background(), rec.ID); err != nil || got != nil {
		t.Fatalf("row still present after rollback: %+v, err=%v", got, err)
	}
}

// Concurrent claims of one pairing code must mint exactly one token.
func TestClaimPairingCodeIsSingleUseUnderRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer database.Close()

	now := time.Now().UTC()
	if err := database.InsertPairedApp(ctx, db.PairedAppRecord{
		ID:          "pair-race",
		ServiceName: "auto-declare",
		AppName:     "Pending Service",
		APIToken:    "kyrec_live_race",
		PairingCode: "424242",
		Status:      "pending",
		ExpiresAt:   now.Add(15 * time.Minute),
		CreatedAt:   now,
	}); err != nil {
		t.Fatalf("InsertPairedApp failed: %v", err)
	}

	const racers = 16
	var wg sync.WaitGroup
	results := make(chan error, racers)
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			<-start
			_, err := database.ClaimPairingCode(ctx, "424242", "kynotes", fmt.Sprintf("claimer-%d", n), "key-test")
			results <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)

	claimed := 0
	for err := range results {
		if err == nil {
			claimed++
		}
	}
	if claimed != 1 {
		t.Fatalf("expected exactly 1 successful claim, got %d", claimed)
	}
}

func TestInsertSessionHonoursSSOLogoutFence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := database.EndSSOSession(ctx, "https://idp.example", "sid-1", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	s := db.SessionRecord{ID: "fenced", UserID: "alice", Role: "viewer", SSOIssuer: "https://idp.example", SSOSubject: "alice",
		SSOSID: "sid-1", ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now()}
	if err := database.InsertSession(ctx, s); err != db.ErrSSOSessionEnded {
		t.Fatalf("fenced login: got %v, want ErrSSOSessionEnded", err)
	}
	if got, err := database.GetSession(ctx, s.ID); err != nil || got != nil {
		t.Fatalf("fenced login left its row behind: %+v %v", got, err)
	}
	s.ID, s.SSOIssuer = "other-issuer", "https://other.example"
	if err := database.InsertSession(ctx, s); err != nil {
		t.Fatalf("another issuer's sid was fenced: %v", err)
	}

	// A subject fence refuses that subject's logins dated before its cutoff, and a
	// late, older logout does not move the cutoff back.
	cutoff := time.Now().Truncate(time.Second)
	if err := database.EndSSOSubject(ctx, "https://idp.example", "bob", cutoff, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := database.EndSSOSubject(ctx, "https://idp.example", "bob", cutoff.Add(-time.Hour), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	bob := db.SessionRecord{ID: "bob-early", UserID: "bob", Role: "viewer", SSOIssuer: "https://idp.example", SSOSubject: "bob",
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: cutoff.Add(-time.Minute)}
	if err := database.InsertSession(ctx, bob); err != db.ErrSSOSessionEnded {
		t.Fatalf("login before the subject cutoff: got %v, want ErrSSOSessionEnded", err)
	}
	if got, err := database.GetSession(ctx, bob.ID); err != nil || got != nil {
		t.Fatalf("subject-fenced login left its row behind: %+v %v", got, err)
	}
	bob.ID, bob.CreatedAt = "bob-late", cutoff
	if err := database.InsertSession(ctx, bob); err != nil {
		t.Fatalf("login at the subject cutoff was fenced: %v", err)
	}
	bob.ID, bob.SSOIssuer, bob.CreatedAt = "bob-other-issuer", "https://other.example", cutoff.Add(-time.Minute)
	if err := database.InsertSession(ctx, bob); err != nil {
		t.Fatalf("another issuer's subject was fenced: %v", err)
	}
}

// A deposit checked against the current key can stall until its key is rotated out and
// retired. Retirement refuses while a row names the key; the insert must refuse once the
// key is retired, or the store acknowledges a capsule whose cards may be destroyed.
func TestCapsuleInsertRefusesARetiredKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	now := time.Now()
	if err := database.InsertRecoveryKey(ctx, db.RecoveryKeyRecord{KeyID: "key-a", PublicKey: []byte{1}, Threshold: 2, TotalShares: 3, ImportedBy: "admin", ImportedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := database.RotateRecoveryKey(ctx, "key-a", db.RecoveryKeyRecord{KeyID: "key-b", PublicKey: []byte{2}, Threshold: 2, TotalShares: 3, ImportedBy: "admin", ImportedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := database.RetireRecoveryKey(ctx, "key-a", "admin", now); err != nil {
		t.Fatal(err)
	}
	late := db.CapsuleRecord{ID: "cap-late", RecoveryKeyID: "key-a", Status: "active", CreatedAt: now, DepositedAt: now}
	if err := database.InsertCapsule(ctx, late); !errors.Is(err, db.ErrRecoveryKeyRetired) {
		t.Fatalf("insert sealed to a retired key: %v", err)
	}
	if got, _ := database.GetCapsule(ctx, "cap-late"); got != nil {
		t.Fatal("a capsule sealed to a retired key was stored")
	}
	late.ID, late.RecoveryKeyID = "cap-current", "key-b"
	if err := database.InsertCapsule(ctx, late); err != nil {
		t.Fatalf("insert sealed to the current key: %v", err)
	}
}

func TestClaimKeepsGeneratedService(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		generated, claim, want string
		mismatch               bool
	}{
		{"kynotes", "", "kynotes", false},
		{"kynotes", "kynotes", "kynotes", false},
		{"kynotes", "kypost", "", true},
		{"auto-declare", "kypost", "kypost", false},
		{"auto-declare", "", "generic", false},
	} {
		t.Run(tc.generated+"/"+tc.claim, func(t *testing.T) {
			d, err := db.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			now := time.Now().UTC()
			if err := d.InsertPairedApp(t.Context(), db.PairedAppRecord{ID: "pair-service", ServiceName: tc.generated, PairingCode: "123456", Status: "pending", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			app, err := d.ClaimPairingCode(t.Context(), "123456", tc.claim, "app", "key")
			if tc.mismatch {
				if !errors.Is(err, db.ErrPairingServiceMismatch) {
					t.Fatalf("got %v", err)
				}
				pending, err := d.GetPairedAppByCode(t.Context(), "123456")
				if err != nil || pending.Status != "pending" || pending.ServiceName != tc.generated {
					t.Fatalf("mismatch changed pending record: %+v %v", pending, err)
				}
				app, err = d.ClaimPairingCode(t.Context(), "123456", tc.generated, "app", "key")
				if err != nil || app.ServiceName != tc.generated {
					t.Fatalf("retry: %+v %v", app, err)
				}
				return
			}
			if err != nil || app.ServiceName != tc.want {
				t.Fatalf("got %+v %v", app, err)
			}
			stored, err := d.GetPairedAppByToken(t.Context(), app.APIToken)
			if err != nil || stored.ServiceName != tc.want {
				t.Fatalf("stored %+v %v", stored, err)
			}
		})
	}
}
