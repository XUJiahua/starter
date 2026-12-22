//go:build starter_e2e

// A disposable loopback-only browser test fixture. Excluded from production builds.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modules"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/flipped-aurora/gin-vue-admin/server/config"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/providers"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/attachmentimport"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/attachments"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/customerimport"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/customers"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modules/workorders"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/projects"

	starterdb "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/dbopen"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/runtime"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func openFixtureDatabase(dsn string) (*gorm.DB, error) {
	return gorm.Open(starterdb.SQLite(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
}

func listenAddress() string {
	port := os.Getenv("STARTER_E2E_BACKEND_PORT")
	if port == "" {
		port = "18888"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1025 || n > 65535 {
		log.Fatal("invalid loopback fixture port")
	}
	return net.JoinHostPort("127.0.0.1", port)
}
func testIdentity(engine *gin.Engine) {
	id, source := os.Getenv("STARTER_E2E_INSTANCE"), os.Getenv("STARTER_E2E_SOURCE_HASH")
	if id == "" || source == "" {
		return
	}
	engine.GET("/__starter/test-instance", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(200, gin.H{"instanceId": id, "sourceHash": source})
	})
}
func fixtureEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func main() {
	root, err := os.MkdirTemp("", "starter-browser-")
	must(err)
	defer os.RemoveAll(root)
	db, err := openFixtureDatabase(filepath.Join(root, "fixture.sqlite"))
	must(err)
	cfg := config.Server{}

	must(migrate.Install(context.Background(), db))
	if statePath := os.Getenv("STARTER_E2E_PROVISIONING_STATE"); statePath != "" {
		// Start an empty business DB in the real production profile. Browser tests
		// invoke the operator CLI as a separate process; no test-only HTTP seed exists.
		cfg.Starter = config.Starter{Environment: "production", Projects: true, Attachments: true, Customers: true, MemberManagement: true, Modules: []string{"workorders"}}
		cfg.System.DbType = "sqlite"
		cfg.System.DisableAutoMigrate = true
		must(migrate.Apply(context.Background(), db))
		must(cfg.ValidateStarter())
		state, err := json.Marshal(map[string]string{"dsn": filepath.Join(root, "fixture.sqlite"), "root": root})
		must(err)
		must(os.WriteFile(statePath, state, 0600))
		gin.SetMode(gin.TestMode)
		engine, err := runtime.New(db, cfg, zap.NewNop())
		must(err)
		testIdentity(engine)
		log.Fatal(http.ListenAndServe(listenAddress(), engine))
		return
	}

	cfg.Starter = config.Starter{Environment: "development", Projects: true, Attachments: true, Customers: true, MemberManagement: true, Modules: []string{"workorders"}}
	cfg.System.DbType = "sqlite"
	cfg.System.DisableAutoMigrate = true
	must(migrate.Apply(context.Background(), db))
	if statePath := os.Getenv("STARTER_E2E_ACCESS_STATE"); statePath != "" {
		state, _ := json.Marshal(map[string]string{"dsn": filepath.Join(root, "fixture.sqlite"), "root": root})
		must(os.WriteFile(statePath, state, 0600))
	}
	service := projects.New(db)
	orders := workorders.New(db)
	users := map[string]identitystore.Account{}
	names := []string{"alice", "bob", "reader", "operator", "newmember", "manager"}
	if os.Getenv("STARTER_E2E_KEYCLOAK_ISSUER") != "" {
		names = append(names, "oidc-unbound")
	}
	for _, name := range names {
		id := uuid.NewString()
		if name == "newmember" {
			id = "00000000-0000-0000-0000-000000000010"
		}
		must(testfixture.Account(context.Background(), db, "gva:"+id))
		var user identitystore.Account
		must(db.Where("id=?", id).Take(&user).Error)
		user.DisplayName = &name
		email := name + "@example.com"
		if name == "oidc-unbound" {
			email = "alice@example.com"
		}
		must(db.Model(&user).Updates(map[string]any{"display_name": name, "email": email}).Error)
		username := name
		if name == "bob" {
			username = "local.bob"
		}
		now := identitystore.Now()
		must(db.Create(&identitystore.PasswordCredential{AccountID: id, Username: &username, PasswordHash: passwordHash(fixtureEnv("STARTER_E2E_PASSWORD", "starter-e2e-password")), Version: 1, ChangedAt: now}).Error)
		users[name] = user
	}
	aliceUUID := users["alice"].ID
	subject := func(name string) string { return "gva:" + users[name].ID }
	catalog := modules.Catalog()
	alpha, e := testfixture.Bootstrap(context.Background(), db, catalog, "alpha", []testfixture.MemberInput{{Subject: subject("alice"), Enabled: true, RoleRead: "own", RoleWrite: "own"}, {Subject: subject("bob"), Enabled: true, RoleRead: "own", RoleWrite: "own"}, {Subject: subject("reader"), Enabled: true, RoleRead: "tenant", RoleWrite: "none"}, {Subject: subject("manager"), Enabled: true, RoleRead: "none", RoleWrite: "none"}}, []string{subject("alice"), subject("bob"), subject("reader")})
	must(e)
	_, e = testfixture.Bootstrap(context.Background(), db, catalog, "beta", []testfixture.MemberInput{{Subject: subject("alice"), Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{subject("alice")})
	must(e)
	// Governance is explicit; Alice retains own-only data rather than receiving
	// the all-data built-in owner role merely to manage members and roles.
	adminPermissions := testfixture.CRUD(catalog, "own", "own")
	managerPermissions := map[string]string{}
	for _, module := range catalog.Modules {
		if module.ID == "platform" {
			continue
		}
		for _, key := range module.Permissions {
			if key.Mode == "manage" {
				adminPermissions[key.Key] = "tenant"
				managerPermissions[key.Key] = "tenant"
			}
		}
	}
	_, e = testfixture.SetPermissions(context.Background(), db, catalog, "alpha", subject("alice"), adminPermissions)
	must(e)
	_, e = testfixture.SetPermissions(context.Background(), db, catalog, "alpha", subject("manager"), managerPermissions)
	must(e)
	_ = alpha
	platform, e := testfixture.Bootstrap(context.Background(), db, catalog, "", nil, nil)
	must(e)
	must(testfixture.BindRole(context.Background(), db, catalog, "", subject("operator"), platform.AdminRole, true))
	for _, name := range []string{"alice", "bob"} {
		ctx := identity.WithPrincipal(context.Background(), identity.GVA(users[name].ID))
		tenant := "alpha"
		if name == "alice" {
			tenant = "beta"
		}
		_, e = customers.New(db).Create(ctx, tenant, map[string]string{"alice": "Beta customer", "bob": "Bob customer"}[name], map[string]string{"alice": "beta-contact", "bob": "peer-contact"}[name])
		must(e)
		_, e = attachments.New(db).Upload(ctx, tenant, map[string]string{"alice": "Beta attachment.txt", "bob": "Bob attachment.txt"}[name], []byte(name+" private bytes"))
		must(e)
		_, e = service.Create(ctx, tenant, map[string]string{"alice": "Beta confidential", "bob": "Bob private"}[name])
		must(e)
		title, status, priority, urgent := map[string]string{"alice": "Beta private order", "bob": "Bob private order"}[name], "open", int64(2), false
		_, e = orders.Create(ctx, tenant, workorders.Input{Title: &title, Status: &status, Priority: &priority, Urgent: &urgent})
		must(e)
	}
	// Explicit import source fixtures only; no legacy application schema/roles.
	must(db.Exec("CREATE TABLE exa_file_upload_and_downloads(id BIGINT PRIMARY KEY,name TEXT,key TEXT,url TEXT,deleted_at TIMESTAMP)").Error)
	must(db.Exec("CREATE TABLE exa_customers(id BIGINT PRIMARY KEY,customer_name TEXT,customer_phone_data TEXT,sys_user_id BIGINT,sys_user_authority_id BIGINT,created_at TIMESTAMP,updated_at TIMESTAMP,deleted_at TIMESTAMP)").Error)

	// Exercise the real offline backfill with an explicit plan before HTTP starts.
	must(db.Exec("INSERT INTO exa_file_upload_and_downloads(id,name,key,url) VALUES(1,'untrusted','legacy.txt','https://unreachable.invalid/never-fetch')").Error)
	legacyRoot := filepath.Join(root, "legacy-snapshot")
	must(os.Mkdir(legacyRoot, 0700))
	legacyBytes := []byte("Reviewed legacy attachment bytes\n")
	must(os.WriteFile(filepath.Join(legacyRoot, "legacy.txt"), legacyBytes, 0600))
	plan := attachmentimport.Plan{Format: attachmentimport.Format, SourceID: "browser-legacy-v1", Entries: []attachmentimport.Entry{{LegacyID: 1, Key: "legacy.txt", TenantID: "alpha", OwnerID: "gva:" + aliceUUID, Name: "Imported private.txt", SizeBytes: int64(len(legacyBytes)), SHA256: attachments.Digest(legacyBytes)}}}
	raw, err := json.Marshal(plan)
	must(err)
	planPath := filepath.Join(root, "import-plan.json")
	must(os.WriteFile(planPath, raw, 0600))
	_, err = attachmentimport.Run(context.Background(), db, planPath, legacyRoot, attachments.Digest(raw), true)
	must(err)

	must(db.Exec("INSERT INTO exa_customers(id,customer_name,customer_phone_data,sys_user_id,sys_user_authority_id) VALUES(1,'Imported customer','+1 legacy',999,888)").Error)
	scan, err := customerimport.Scan(context.Background(), db, 0, 100)
	must(err)
	customerPlan := customerimport.Plan{Format: customerimport.Format, SourceID: "browser-legacy-customers-v1", Entries: []customerimport.Entry{{LegacyID: 1, SourceSHA256: scan.Items[0].SourceSHA256, TenantID: "alpha", OwnerID: "gva:" + aliceUUID}}}
	customerRaw, err := json.Marshal(customerPlan)
	must(err)
	customerPath := filepath.Join(root, "customer-plan.json")
	must(os.WriteFile(customerPath, customerRaw, 0600))
	checkedCustomers, err := customerimport.Run(context.Background(), db, customerPath, "", false)
	must(err)
	_, err = customerimport.Run(context.Background(), db, customerPath, checkedCustomers.PlanSHA256, true)
	must(err)
	if issuer := os.Getenv("STARTER_E2E_KEYCLOAK_ISSUER"); issuer != "" {
		cfg.Starter.Auth.Mode = "mixed"
		cfg.Starter.OIDC.PublicBaseURL = "http://127.0.0.1:" + webPort() + "/api"
		for _, key := range []string{"STARTER_PROVIDER_SECRET_KEY", "STARTER_SESSION_KEY"} {
			if os.Getenv(key) == "" {
				value := make([]byte, identitystore.EncryptionKeyBytes)
				_, err := rand.Read(value)
				must(err)
				must(os.Setenv(key, base64.StdEncoding.EncodeToString(value)))
			}
		}
		decoded, err := base64.StdEncoding.DecodeString(os.Getenv("STARTER_PROVIDER_SECRET_KEY"))
		must(err)
		vault, err := identitystore.NewVault(decoded)
		must(err)
		ps, err := providers.New(identityadmin.New(db, catalog, "mixed", true), vault, oidchttp.Policy{Development: true})
		must(err)
		check, err := ps.Test(testfixture.Actor(subject("operator")), providers.TestInput{Connection: oidcclient.Connection{Issuer: issuer, ClientID: "starter-web", ClientSecret: fixtureEnv("STARTER_E2E_OIDC_SECRET", "starter-e2e-client-secret")}})
		must(err)
		_, err = ps.Save(testfixture.Actor(subject("operator")), check.ProviderID, providers.SaveInput{Name: "Keycloak", CheckID: check.CheckID, AllowJIT: true, DisplayNameClaim: "name", EmailClaim: "email", EmailVerifiedClaim: "email_verified", Reason: "disposable online governance fixture"}, false)
		must(err)
	}
	must(cfg.ValidateStarter())
	gin.SetMode(gin.TestMode)
	engine, err := runtime.New(db, cfg, zap.NewNop())
	must(err)
	testIdentity(engine)
	log.Fatal(http.ListenAndServe(listenAddress(), engine))
}

func webPort() string {
	if p := os.Getenv("STARTER_E2E_WEB_PORT"); p != "" {
		return p
	}
	return "18080"
}

func passwordHash(raw string) string {
	v, err := bcrypt.GenerateFromPassword([]byte(raw), bcrypt.DefaultCost)
	must(err)
	return string(v)
}
