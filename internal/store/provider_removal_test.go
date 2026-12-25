package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
	"github.com/sulaimantok/semar/internal/store/storetest"
)

// providerTables are the tables that hold rows of a provider.
var providerTables = []string{"provider_credentials", "project_mappings", "role_bindings", "resources",
	"resource_changes", "provider_sync_status", "console_tokens"}

func countRows(t *testing.T, st *store.Store, table, providerID string) int {
	t.Helper()
	n, err := st.CountForTest(context.Background(), `SELECT count(*) FROM `+table+` WHERE provider_id = $1`, providerID)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// fillProvider stores one row about the provider in each of providerTables.
func fillProvider(t *testing.T, st *store.Store, providerID string) {
	t.Helper()
	ctx := context.Background()
	project := providerID + "-team"
	if _, err := st.CreateProject(ctx, projectModel(project)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnsureBootstrapAdmin(ctx, "admin", "h"); err != nil {
		t.Fatal(err)
	}
	u, err := st.UserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO provider_credentials (id, provider_id, purpose, scope, kek_version, wrapped_dek, ciphertext)
		 VALUES (gen_random_uuid(), $1, 'discovery', 'provider', 'v1', 'x', 'x')`,
		`INSERT INTO project_mappings (project_id, provider_id, external_scope) VALUES ($1 || '-team', $1, 'pool:a')`,
		`INSERT INTO role_bindings (subject_type, subject_id, role, provider_id) VALUES ('user', 'someone', 'operator', $1)`,
		`INSERT INTO resources (provider_id, kind, external_id, spec_hash, observed_at, first_seen_at) VALUES ($1, 'vm', '100', 'x', now(), now())`,
		`INSERT INTO resource_changes (provider_id, kind, external_id, change, observed_at) VALUES ($1, 'vm', '100', 'created', now())`,
		`INSERT INTO provider_sync_status (provider_id, status, last_attempt_at) VALUES ($1, 'healthy', now())`,
	} {
		if err := st.ExecForTest(ctx, q, providerID); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := st.CreateConsoleToken(ctx, store.ConsoleToken{TokenHash: []byte(providerID), UserID: u.ID, SessionHash: []byte("s"),
		ProviderID: providerID, ExternalID: "100", Kind: "vnc", ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteProviderDeletesEverythingAboutIt(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	for _, id := range []string{"gone", "kept"} {
		mustCreate(t, st, provider(id, "fp-"+id))
		fillProvider(t, st, id)
	}
	if err := st.DeleteProvider(ctx, "gone"); err != nil {
		t.Fatal(err)
	}
	for _, table := range providerTables {
		if n := countRows(t, st, table, "gone"); n != 0 {
			t.Errorf("%s keeps %d rows of the removed provider", table, n)
		}
		if n := countRows(t, st, table, "kept"); n != 1 {
			t.Errorf("%s has %d rows of the other provider, want 1", table, n)
		}
	}
	if _, err := st.ConsumeConsoleToken(ctx, []byte("gone"), []byte("s")); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("console token of the removed provider: %v, want ErrNotFound", err)
	}
}

func TestMigrationPurgesSoftDeletedProviders(t *testing.T) {
	dbURL := storetest.NewDatabase(t)
	ctx := context.Background()
	if err := store.MigrateTo(ctx, dbURL, 8); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	for _, id := range []string{"gone", "kept"} {
		mustCreate(t, st, provider(id, "fp-"+id))
		fillProvider(t, st, id)
		if _, err := st.AppendAudit(ctx, store.AuditEvent{Actor: "admin", Action: "provider.create", Target: id, Outcome: store.AuditSuccess}); err != nil {
			t.Fatal(err)
		}
	}
	// What DeleteProvider did before this migration.
	for _, q := range []string{
		`UPDATE providers SET deleted_at = now() WHERE id = 'gone'`,
		`DELETE FROM provider_credentials WHERE provider_id = 'gone'`,
	} {
		if err := st.ExecForTest(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.Migrate(ctx, dbURL); err != nil {
		t.Fatal(err)
	}
	for _, table := range providerTables {
		if gone, kept := countRows(t, st, table, "gone"), countRows(t, st, table, "kept"); gone != 0 || kept != 1 {
			t.Errorf("%s: %d rows of the removed provider and %d of the active one, want 0 and 1", table, gone, kept)
		}
	}
	if n, err := st.VerifyAuditChain(ctx); err != nil || n != 2 {
		t.Errorf("audit chain: %d events, %v; want 2", n, err)
	}
	mustCreate(t, st, provider("gone", "fp-gone"))

	// A semar-api of the previous release cannot hide a provider any more.
	if err := st.ExecForTest(ctx, `UPDATE providers SET deleted_at = now() WHERE id = 'kept'`); err == nil {
		t.Error("a provider can still be soft-deleted")
	}
}

func TestSyncOfRemovedProviderDoesNotReachItsSuccessor(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	old, err := st.CreateProvider(ctx, provider("pve-lab", "fp"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteProvider(ctx, "pve-lab"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordSyncFailure(ctx, "pve-lab", old.CreatedAt, "late"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("late failure after removal: %v, want ErrNotFound", err)
	}
	cur, err := st.CreateProvider(ctx, provider("pve-lab", "fp"))
	if err != nil {
		t.Fatal(err)
	}

	late := snapshot(t0, vm("100", "old", "", 1))
	late.ProviderCreatedAt = old.CreatedAt
	if _, err := st.ApplySnapshot(ctx, late, 3); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("late snapshot: %v, want ErrNotFound", err)
	}
	if _, err := st.RecordSyncFailure(ctx, "pve-lab", old.CreatedAt, "late"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("late failure: %v, want ErrNotFound", err)
	}
	if _, err := st.RecordProviderValidation(ctx, old, "old-cloud", nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("late connection check: %v, want ErrNotFound", err)
	}
	for _, table := range []string{"resources", "resource_changes", "provider_sync_status"} {
		if n := countRows(t, st, table, "pve-lab"); n != 0 {
			t.Errorf("%s has %d rows of the removed provider", table, n)
		}
	}

	fresh := snapshot(t0, vm("100", "new", "", 1))
	fresh.ProviderCreatedAt = cur.CreatedAt
	if res, err := st.ApplySnapshot(ctx, fresh, 3); err != nil || res.Created != 1 {
		t.Fatalf("snapshot of the new provider = %+v, %v", res, err)
	}
}

func TestRemovalDuringSyncLeavesNoRows(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	rs := make([]store.ObservedResource, 300)
	for i := range rs {
		rs[i] = vm(fmt.Sprintf("vm-%d", i), "x", "", 1)
	}
	for round := range 10 {
		p, err := st.CreateProvider(ctx, provider("pve-lab", "fp"))
		if err != nil {
			t.Fatal(err)
		}
		snap := snapshot(t0, rs...)
		snap.ProviderCreatedAt = p.CreatedAt
		var wg sync.WaitGroup
		var applyErr, deleteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, applyErr = st.ApplySnapshot(ctx, snap, 3)
		}()
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(round) * 2 * time.Millisecond)
			deleteErr = st.DeleteProvider(ctx, p.ID)
		}()
		wg.Wait()
		if deleteErr != nil {
			t.Fatalf("round %d: delete: %v", round, deleteErr)
		}
		if applyErr != nil && !errors.Is(applyErr, store.ErrNotFound) {
			t.Fatalf("round %d: sync: %v, want success or ErrNotFound", round, applyErr)
		}
		for _, table := range []string{"resources", "resource_changes", "provider_sync_status"} {
			if n := countRows(t, st, table, "pve-lab"); n != 0 {
				t.Fatalf("round %d: %s has %d rows after removal", round, table, n)
			}
		}
	}
}

func TestDeleteProviderKeepsProjects(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	mustCreate(t, st, provider("pve-lab", "fp"))
	fillProvider(t, st, "pve-lab")
	if err := st.DeleteProvider(ctx, "pve-lab"); err != nil {
		t.Fatal(err)
	}
	if ps, err := st.ListProjects(ctx); err != nil || len(ps) != 1 {
		t.Fatalf("projects = %+v, %v; want the project kept", ps, err)
	}
	if _, err := st.CreateProjectMapping(ctx, model.ProjectMapping{ProjectID: "pve-lab-team", ProviderID: "pve-lab", ExternalScope: "x"}); !errors.Is(err, store.ErrInvalidReference) {
		t.Fatalf("mapping to a removed provider: %v, want ErrInvalidReference", err)
	}
}
