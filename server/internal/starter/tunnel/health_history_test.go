package tunnel

import (
	"context"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func healthRow(app Application, p HealthProfile, now time.Time) HealthSample {
	healthy := false
	return HealthSample{ID: uuid.NewString(), ApplicationID: app.ID, TenantID: app.TenantID, SiteID: app.SiteID, ProfileVersion: p.Version, RoutingRevision: app.RoutingRevision, ObservedAt: now.UTC(), Online: true, Reachable: true, Healthy: &healthy, HTTPStatus: 503, LatencyMS: 10, Code: "health_failed", Stage: "target_http", RequestID: uuid.NewString()}
}

func insertHealth(t *testing.T, f *serviceFixture, row HealthSample, now time.Time) bool {
	t.Helper()
	var stored bool
	err := identitystore.Locked(context.Background(), f.db, func(tx *gorm.DB) error {
		var err error
		stored, err = storeHealthSample(tx, row, now)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

// Real SQL exercises limits without creating or loading rows in Go. UUID text
// is not an input boundary here: these are explicit synthetic owned DB rows.
func seedHealthRows(t *testing.T, f *serviceFixture, app Application, count int, when time.Time) {
	t.Helper()
	err := f.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<?)
 INSERT INTO starter_tunnel_health_samples(id,application_id,tenant_id,site_id,profile_version,routing_revision,observed_at,online,reachable,healthy,http_status,latency_ms,code,stage,request_id)
 SELECT CAST(i AS VARCHAR(36)),?,?,?,1,1,?,TRUE,TRUE,FALSE,503,1,'health_failed','target_http',? FROM n`, count, app.ID, app.TenantID, app.SiteID, when.UTC(), uuid.NewString()).Error
	if err != nil {
		t.Fatal(err)
	}
}

func TestHealthHistoryLastSlotAndBoundedIndependentTTL(t *testing.T) {
	f, app, p := configuredHealth(t)
	now := time.Now().UTC()
	seedHealthRows(t, f, app, healthPerApplication-1, now)
	dbs := []*gorm.DB{f.db, f.db}
	if dsn := os.Getenv("STARTER_TEST_POSTGRES_DSN"); dsn != "" {
		var schema string
		if err := f.db.Raw("SELECT current_schema()").Scan(&schema).Error; err != nil {
			t.Fatal("owned schema unavailable")
		}
		address, err := url.Parse(dsn)
		if err != nil {
			t.Fatal("private DSN invalid")
		}
		query := address.Query()
		query.Set("search_path", schema)
		address.RawQuery = query.Encode()
		other, err := gorm.Open(postgres.Open(address.String()), &gorm.Config{Logger: logger.Discard})
		if err != nil {
			t.Fatal("second owned connection unavailable")
		}
		pool, err := other.DB()
		if err != nil {
			t.Fatal("second owned pool unavailable")
		}
		pool.SetMaxOpenConns(1)
		t.Cleanup(func() { pool.Close() })
		dbs[1] = other
	}
	var stored [2]bool
	var failures [2]error
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range stored {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			failures[i] = identitystore.Locked(context.Background(), dbs[i], func(tx *gorm.DB) error {
				var err error
				stored[i], err = storeHealthSample(tx, healthRow(app, p, now), now)
				return err
			})
		}(i)
	}
	close(start)
	wg.Wait()
	if failures[0] != nil || failures[1] != nil || stored[0] == stored[1] {
		t.Fatal("last slot did not admit exactly one", failures, stored)
	}
	var count int64
	if err := f.db.Model(&HealthSample{}).Count(&count).Error; err != nil || count != healthPerApplication {
		t.Fatal("per-app capacity exceeded", count, err)
	}
	// Cleanup has progress without another successful sample and removes at
	// most 256, including the exact 7-day boundary in a non-UTC input zone.
	boundary := now.Add(-healthRetention).In(time.FixedZone("fixture", 8*3600))
	if err := f.db.Model(&HealthSample{}).Where("1=1").Update("observed_at", boundary.UTC()).Error; err != nil {
		t.Fatal(err)
	}
	removed, err := f.s.cleanupHealthHistory(context.Background(), now.In(time.FixedZone("fixture", 8*3600)))
	if err != nil || removed != healthCleanupBatch {
		t.Fatal("independent TTL not bounded", removed, err)
	}
	rows, err := f.s.HealthHistory(f.alice, "alpha", app.ID, healthRetention, 100, 0)
	if err != nil || len(rows) != 0 {
		t.Fatal("expired rows visible while cleanup incomplete", err)
	}
}

func TestHealthHistoryGlobalCapacityDoesNotDisguiseRejectionAsHealthy(t *testing.T) {
	f, app, p := configuredHealth(t)
	now := time.Now().UTC()
	seedHealthRows(t, f, app, healthGlobal, now)
	var otherSite Site
	if err := f.db.Where("id=?", app.SiteID).Take(&otherSite).Error; err != nil {
		t.Fatal(err)
	}
	other := createApp(t, f, f.alice, otherSite, "other.example")
	if insertHealth(t, f, healthRow(other, p, now), now) {
		t.Fatal("global capacity exceeded")
	}
	var count int64
	if err := f.db.Model(&HealthSample{}).Count(&count).Error; err != nil || count != healthGlobal {
		t.Fatal("rejected write changed history", count, err)
	}
}

func TestHealthHistoryCurrentScopeFinitePayloadAndStorageFault(t *testing.T) {
	f, app, p := configuredHealth(t)
	now := time.Now().UTC()
	row := healthRow(app, p, now)
	if !insertHealth(t, f, row, now) {
		t.Fatal("real 503 result not stored")
	}
	rows, err := f.s.HealthHistory(f.alice, "alpha", app.ID, time.Hour, 100, 0)
	if err != nil || len(rows) != 1 || rows[0].Healthy == nil || *rows[0].Healthy || !rows[0].Reachable {
		t.Fatal("reachability confused with health", rows, err)
	}
	_, err = f.s.HealthHistory(f.bob, "alpha", app.ID, time.Hour, 100, 0)
	requireError(t, err, ErrNotFound)
	_, err = f.s.HealthHistory(f.alice, "beta", app.ID, time.Hour, 100, 0)
	requireError(t, err, ErrNotFound)
	for _, input := range []struct {
		window        time.Duration
		limit, offset int
	}{{time.Minute, 100, 0}, {time.Hour, 101, 0}, {time.Hour, 100, -1}, {time.Hour, 100, healthGlobal + 1}} {
		_, err = f.s.HealthHistory(f.alice, "alpha", app.ID, input.window, input.limit, input.offset)
		requireError(t, err, ErrInvalid)
	}
	for _, change := range []func(*HealthSample){
		func(r *HealthSample) { r.Code = "private URL token arbitrary text" },
		func(r *HealthSample) { r.Stage = "http://internal/" },
		func(r *HealthSample) { r.Code = "unknown" },
		func(r *HealthSample) { r.Reachable = false },
		func(r *HealthSample) { r.RequestID = "forged" },
		func(r *HealthSample) { r.LatencyMS = 2001 },
	} {
		bad := healthRow(app, p, now)
		change(&bad)
		if validHealthSample(bad, now) {
			t.Fatal("non-finite/inconsistent sample accepted")
		}
	}
	const hook = "synthetic-health-storage-fault"
	primary := errors.New("synthetic storage failure")
	if err := f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == (HealthSample{}).TableName() {
			tx.AddError(primary)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.db.Callback().Create().Remove(hook) })
	result := healthRow(app, p, now)
	stored := true
	err = identitystore.Locked(context.Background(), f.db, func(tx *gorm.DB) error {
		var err error
		stored, err = storeHealthSample(tx, result, now)
		return err
	})
	if !errors.Is(err, primary) || stored || result.Healthy == nil || *result.Healthy || !result.Reachable || result.HTTPStatus != 503 {
		t.Fatal("storage error changed actual observation or stored flag", err)
	}
	if err := f.db.Model(&Application{}).Where("id=?", app.ID).Update("owner_id", "gva:"+uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}
	_, err = f.s.HealthHistory(f.alice, "alpha", app.ID, time.Hour, 100, 0)
	requireError(t, err, ErrNotFound)
}

func TestHealthOfflineResetRevokesDelegationsAndAuditFailureRetainsAuthority(t *testing.T) {
	for _, machine := range []bool{false, true} {
		t.Run(map[bool]string{false: "profile", true: "restore"}[machine], func(t *testing.T) {
			f, app, p := configuredHealth(t)
			grant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
			if err != nil {
				t.Fatal(err)
			}
			reset := func() error {
				if machine {
					_, err := ResetMachineCredentials(context.Background(), f.db, true)
					return err
				}
				_, err := ResetGatewaySessions(context.Background(), f.db, true)
				return err
			}
			const hook = "synthetic-health-reset-audit"
			if err = f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
				if tx.Statement.Table == "starter_audit_events" {
					tx.AddError(errors.New("synthetic audit failure"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			if err = reset(); err == nil {
				t.Fatal("unaudited reset accepted")
			}
			f.db.Callback().Create().Remove(hook)
			var d healthDelegation
			if err = f.db.Where("id=?", grant.Reference).Take(&d).Error; err != nil || d.State != "active" || d.Version != 1 {
				t.Fatal("reset audit failure did not roll back", err)
			}
			if err = reset(); err != nil {
				t.Fatal(err)
			}
			if err = f.db.Where("id=?", grant.Reference).Take(&d).Error; err != nil || d.State != "revoked" || d.Version != 2 {
				t.Fatal("offline reset retained monitoring authority", err)
			}
		})
	}
}

func TestHealthAttemptFinalAuthorizationRejectsRevokeRegrantAndProfileABA(t *testing.T) {
	for _, change := range []string{"revocation", "role-aba", "profile", "target", "rename"} {
		t.Run(change, func(t *testing.T) {
			f, app, p := configuredHealth(t)
			grant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
			if err != nil {
				t.Fatal(err)
			}
			start, err := f.s.captureScheduledHealth(context.Background(), grant.Reference)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "revocation":
				_, err = f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{ProfileVersion: grant.ProfileVersion, ApplicationVersion: app.Version})
			case "role-aba":
				err = f.db.Table("starter_roles").Where("id=?", f.roles["alpha"]).Update("version", gorm.Expr("version+2")).Error
			case "profile":
				_, err = f.s.ConfigureHealth(f.alice, "alpha", app.ID, HealthProfileInput{Enabled: true, Path: "/changed", Version: grant.ProfileVersion, ApplicationVersion: app.Version})
			case "target":
				err = f.db.Model(&Application{}).Where("id=?", app.ID).Update("routing_revision", gorm.Expr("routing_revision+1")).Error
			case "rename":
				err = f.db.Model(&Application{}).Where("id=?", app.ID).Updates(map[string]any{"title": "display name", "version": gorm.Expr("version+1")}).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			stored, _, err := f.s.commitScheduledHealth(context.Background(), start, syntheticHealthProof(t, f, app), healthRow(app, p, now), func() bool { return true })
			var count int64
			if e := f.db.Model(&HealthSample{}).Count(&count).Error; e != nil {
				t.Fatal(e)
			}
			if change == "rename" {
				if err != nil || !stored || count != 1 {
					t.Fatal("display rename revoked unrelated monitor", err)
				}
			} else if err == nil || stored || count != 0 {
				t.Fatal("stale async observation committed", err)
			}
		})
	}
}

// DB-fence-only fixture; actual scheduled nonce/proof and network behavior are
// tested separately at Module level with the original real WSS Agent fixture.
func syntheticHealthProof(t *testing.T, f *serviceFixture, app Application) connectionSnapshot {
	t.Helper()
	var agent Agent
	var site Site
	if err := f.db.Where("site_id=?", app.SiteID).Take(&agent).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("id=?", app.SiteID).Take(&site).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&Agent{}).Where("id=?", agent.ID).Update("credential_hash", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa").Error; err != nil {
		t.Fatal(err)
	}
	hello := testConnectionHello()
	now := time.Now().UTC()
	row := agentApproval{AgentID: agent.ID, TenantID: app.TenantID, OwnerID: agent.OwnerID, SiteID: app.SiteID, Generation: agent.Generation, SiteRevision: site.SafetyRevision, ConfigHash: hello.ConfigHash, TargetsHash: targetSetHash([]Application{app}), BuildID: hello.BuildID, SourceHash: hello.SourceHash, SourceRevision: hello.Revision, Capability: hello.Capability, Approved: true, ApprovedBy: app.OwnerID, AuthorityVersion: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Version: 1, ApprovedAt: now, UpdatedAt: now}
	if err := f.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return connectionSnapshot{Binding: connectionBinding{Identity: AgentIdentity{TenantID: app.TenantID, SiteID: app.SiteID, AgentID: agent.ID, Generation: agent.Generation}, Nonce: uuid.NewString(), Sequence: 1, Hello: hello, SiteRevision: site.SafetyRevision}, Proof: approvalProof(row)}
}
