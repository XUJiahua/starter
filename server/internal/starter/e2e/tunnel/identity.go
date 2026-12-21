package main

// Explicit disposable fixture commands. No production command imports this
// package. OIDC personas require real JIT; core personas use canonical local
// creation/password rotation. Both use the same audited governance matrix.
import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modules"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/passwordauth"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/providers"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type identityConfiguration struct {
	Action          string          `json:"action"`
	Component       string          `json:"component"`
	Name            string          `json:"name"`
	Issuer          string          `json:"issuer"`
	ExternalSubject string          `json:"externalSubject"`
	Operator        string          `json:"operator"`
	ProviderID      string          `json:"providerId"`
	ClientID        string          `json:"clientId"`
	Policy          oidchttp.Policy `json:"policy"`
	EntryID         string          `json:"entryId"`
}

func identityFixture(c configuration) error {
	in := c.Identity
	if in == nil || !map[string]bool{"control": true, "a": true, "b": true}[in.Component] {
		return errors.New("finite identity component required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, e := gorm.Open(postgres.Open(os.Getenv("STARTER_DATABASE_DSN")), &gorm.Config{Logger: logger.Discard})
	if e != nil {
		return e
	}
	pool, e := db.DB()
	if e != nil {
		return e
	}
	defer pool.Close()
	pool.SetMaxOpenConns(2)
	if e = migrate.Check(ctx, db); e != nil {
		return e
	}
	catalog := modules.Catalog()
	admin := identityadmin.New(db, catalog, "mixed", true)
	switch in.Action {
	case "shared-native-sites":
		// Explicit disposable seed after actual JIT and governance. Only the
		// already operator-approved IDs are reserved before controller startup;
		// no human identity/account/session is manufactured by this command.
		if in.Component != "control" || in.EntryID == "" || in.Issuer == "" || in.ExternalSubject == "" {
			return errors.New("owned post-JIT shared fixture required")
		}
		var external identitystore.ExternalIdentity
		if e = db.WithContext(ctx).Where("issuer=? AND external_subject=? AND link_state='bound' AND authenticated_at IS NOT NULL", in.Issuer, in.ExternalSubject).Take(&external).Error; e != nil {
			return e
		}
		if external.AccountID == nil {
			return errors.New("real JIT account required")
		}
		principal, e := identity.FromContext(testfixture.Actor("gva:" + *external.AccountID))
		if e != nil {
			return e
		}
		actor := identity.WithPrincipal(ctx, principal)
		sites := map[string]string{}
		e = identitystore.Locked(actor, db, func(tx *gorm.DB) error {
			var entry tunnel.Entry
			if err := tx.Where("id=? AND enabled=? AND profile=?", in.EntryID, true, "example-shared-v1").Take(&entry).Error; err != nil {
				return err
			}
			var profile tunnel.SharedProfile
			if json.Unmarshal([]byte(entry.Routes), &profile) != nil || profile.OIDCIssuer != in.Issuer || len(profile.Routes) != 2 {
				return errors.New("exact native shared fixture approval required")
			}
			for _, route := range profile.Routes {
				id, err := uuid.Parse(route.SiteID)
				if err != nil || id.String() != route.SiteID || (route.Tenant != "alpha" && route.Tenant != "beta") || sites[route.Tenant] != "" || route.OIDCClientID == "" {
					return errors.New("fixed shared site seed mismatch")
				}
				d, err := access.NewGuard(tx, tunnel.Spec).AuthorizeAll(actor, route.Tenant, []string{"tunnel.sites.create"})
				if err != nil {
					return err
				}
				now := time.Now().UTC().Truncate(time.Microsecond)
				site := tunnel.Site{Record: tunnel.Record{ID: route.SiteID, TenantID: route.Tenant, OwnerID: d.Principal().Subject, Title: "事项站点 · " + route.Tenant, Enabled: true, Version: 1, CreatedAt: now, UpdatedAt: now}, SafetyRevision: 1}
				if err := tx.Create(&site).Error; err != nil {
					return err
				}
				if err := tx.Create(&audit.Event{ID: uuid.NewString(), TenantID: route.Tenant, Actor: d.Principal().Subject, Action: "tunnel.sites.create", ResourceID: site.ID, CreatedAt: now}).Error; err != nil {
					return err
				}
				sites[route.Tenant] = site.ID
			}
			return nil
		})
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"sites": sites, "postJIT": true, "owner": principal.Subject})
	case "shared-sites":
		// Create both parents before the offline operator pins their actual IDs.
		// Obtain the actor via the same local login service as the control plane.
		if in.Component != "control" {
			return errors.New("control required")
		}
		local := passwordauth.New(db, true)
		login, err := local.Login(ctx, "tunnel-alice", os.Getenv("FIXTURE_PERSONA_PASSWORD"))
		if err != nil {
			return err
		}
		actor, _, err := local.Authenticate(ctx, login.Token, false)
		if err != nil {
			return err
		}
		service := tunnel.NewService(db, tunnel.ServiceOptions{})
		sites := map[string]string{}
		for _, tenant := range []string{"alpha", "beta"} {
			site, err := service.CreateSite(actor, tenant, tunnel.SiteInput{Title: "事项站点 · " + tenant, Enabled: true})
			if err != nil {
				return err
			}
			sites[tenant] = site.ID
		}
		if err = local.Logout(ctx, login.Token); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(sites)
	case "bootstrap":
		a, e := admin.Init(ctx, identityadmin.AccountInput{Username: "fixture.operator", DisplayName: "Disposable fixture operator", TemporaryPassword: os.Getenv("FIXTURE_TEMPORARY_PASSWORD"), Reason: "explicit owned tunnel fixture"})
		if e != nil {
			return e
		}
		local := passwordauth.New(db, true)
		login, e := local.Login(ctx, "fixture.operator", os.Getenv("FIXTURE_TEMPORARY_PASSWORD"))
		if e != nil {
			return e
		}
		restricted, _, e := local.Authenticate(ctx, login.Token, true)
		if e != nil {
			return e
		}
		if e = local.ChangePassword(restricted, os.Getenv("FIXTURE_TEMPORARY_PASSWORD"), os.Getenv("FIXTURE_OPERATOR_PASSWORD")); e != nil {
			return e
		}
		for _, tenant := range []string{"alpha", "beta"} {
			if in.Component != "control" && tenant == "beta" {
				continue
			}
			if _, e = testfixture.Bootstrap(ctx, db, catalog, tenant, nil, nil); e != nil {
				return e
			}
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"subject": "gva:" + a.ID})
	case "provider", "rotate-provider":
		if in.Issuer == "" || in.ClientID == "" {
			return errors.New("explicit owned provider required")
		}
		local := passwordauth.New(db, true)
		login, e := local.Login(ctx, "fixture.operator", os.Getenv("FIXTURE_OPERATOR_PASSWORD"))
		if e != nil {
			return e
		}
		actor, _, e := local.Authenticate(ctx, login.Token, false)
		if e != nil {
			return e
		}
		key, e := base64.StdEncoding.DecodeString(os.Getenv("STARTER_PROVIDER_SECRET_KEY"))
		if e != nil {
			return e
		}
		vault, e := identitystore.NewVault(key)
		if e != nil {
			return e
		}
		ps, e := providers.New(admin, vault, in.Policy)
		if e != nil {
			return e
		}
		test := providers.TestInput{Connection: oidcclient.Connection{Issuer: in.Issuer, ClientID: in.ClientID, ClientSecret: os.Getenv("FIXTURE_CLIENT_SECRET"), Scopes: []string{"openid", "profile", "email"}}}
		save := providers.SaveInput{Name: "本任务 Keycloak", AllowJIT: true, DisplayNameClaim: "name", EmailClaim: "email", EmailVerifiedClaim: "email_verified", Reason: "explicit owned online provider setup"}
		rotate := in.Action == "rotate-provider"
		var old identitystore.Provider
		if rotate {
			old, e = ps.Get(actor, in.ProviderID)
			if e != nil {
				return e
			}
			if !old.Enabled || old.ClientID != in.ClientID || old.Issuer != in.Issuer || test.ClientSecret == "" {
				return errors.New("expected enabled fixture client")
			}
			if e = ps.Disable(actor, old.ID, providers.StateInput{Version: old.Version, Reason: "owned client secret maintenance"}); e != nil {
				return e
			}
			test.ID, test.ExpectedVersion = old.ID, old.Version+1
			save = providers.SaveInput{ExpectedVersion: test.ExpectedVersion, Name: old.Name, AllowJIT: old.AllowJIT, DisplayNameClaim: old.DisplayNameClaim, EmailClaim: old.EmailClaim, EmailVerifiedClaim: old.EmailVerifiedClaim, Reason: "restore owned fixture client after rotation"}
		}
		checked, e := ps.Test(actor, test)
		if e != nil {
			return e
		}
		save.CheckID = checked.CheckID
		provider, e := ps.Save(actor, checked.ProviderID, save, rotate)
		if e != nil {
			return e
		}
		if rotate && (!provider.Enabled || provider.ID != old.ID || provider.Version != old.Version+2 || provider.AuthRevision != old.AuthRevision+1) {
			return errors.New("fixture provider rotation incomplete")
		}
		if e = local.Logout(ctx, login.Token); e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"providerId": provider.ID, "checkMode": provider.SessionCheckMode})
	case "persona", "local-persona":
		if !map[string]bool{"alice": true, "reader": true, "manager": true, "connector": true, "foreignowner": true, "operator": true, "governor": true, "nomember": true, "unbound": true, "preparer": true, "registrar": true}[in.Name] {
			return errors.New("finite persona required")
		}
		if (in.Name == "preparer" || in.Name == "registrar") && in.Component != "control" {
			return errors.New("handoff persona requires control component")
		}
		var accountID string
		if in.Action == "local-persona" {
			local := passwordauth.New(db, true)
			login, err := local.Login(ctx, "fixture.operator", os.Getenv("FIXTURE_OPERATOR_PASSWORD"))
			if err != nil {
				return err
			}
			actor, _, err := local.Authenticate(ctx, login.Token, false)
			if err != nil {
				return err
			}
			created, err := admin.CreateAccount(actor, "", identityadmin.AccountInput{Username: "tunnel-" + in.Name, DisplayName: "Disposable " + in.Name, Reason: "explicit owned core tunnel persona"})
			if err != nil {
				return err
			}
			if err = local.Logout(ctx, login.Token); err != nil {
				return err
			}
			restricted, err := local.Login(ctx, "tunnel-"+in.Name, created.TemporaryPassword)
			if err != nil {
				return err
			}
			person, _, err := local.Authenticate(ctx, restricted.Token, true)
			if err != nil {
				return err
			}
			if err = local.ChangePassword(person, created.TemporaryPassword, os.Getenv("FIXTURE_PERSONA_PASSWORD")); err != nil {
				return err
			}
			accountID = created.ID
		} else {
			var external identitystore.ExternalIdentity
			if e = db.WithContext(ctx).Where("issuer=? AND external_subject=? AND link_state='bound' AND authenticated_at IS NOT NULL", in.Issuer, in.ExternalSubject).Take(&external).Error; e != nil {
				return e
			}
			if external.AccountID == nil {
				return errors.New("real bare JIT identity required")
			}
			accountID = *external.AccountID
		}
		subject := "gva:" + accountID
		// The operator calls this once after observing the bare account, never on an
		// already governed account or as a way to undo a revocation during a case.
		var count int64
		if e = db.Model(&identitystore.Member{}).Where("account_id=?", accountID).Count(&count).Error; e != nil {
			return e
		}
		if count != 0 {
			return errors.New("persona already has membership")
		}
		if in.Name == "unbound" || in.Name == "nomember" {
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"subject": subject, "bare": true})
		}
		if in.Name == "operator" {
			platform, e := testfixture.Bootstrap(ctx, db, catalog, "", nil, nil)
			if e != nil {
				return e
			}
			if e = testfixture.BindRole(ctx, db, catalog, "", subject, platform.AdminRole, true); e != nil {
				return e
			}
		} else {
			for _, tenant := range []string{"alpha", "beta"} {
				if tenant == "beta" && (in.Component != "control" || in.Name != "alice") {
					continue
				}
				var owner identitystore.Member
				e = db.Raw(`SELECT m.* FROM starter_tenant_members m JOIN starter_tenant_assignments x ON x.member_id=m.id AND x.tenant_id=m.tenant_id JOIN starter_roles r ON r.id=x.role_id AND r.builtin_key='tenant_owner' WHERE m.tenant_id=? ORDER BY m.id LIMIT 1`, tenant).Scan(&owner).Error
				if e != nil {
					return e
				}
				if owner.ID == "" {
					return errors.New("fixture owner missing")
				}
				actor := testfixture.Actor("gva:" + owner.AccountID)
				if _, e = admin.AddMember(actor, tenant, identityadmin.AddMemberInput{AccountID: accountID, Reason: "explicit post-JIT fixture membership"}); e != nil {
					return e
				}
				if in.Name == "governor" {
					var role identitystore.Role
					if e = db.Where("tenant_id=? AND builtin_key='tenant_owner'", tenant).Take(&role).Error; e != nil {
						return e
					}
					if e = testfixture.BindRole(ctx, db, catalog, tenant, subject, role.ID, true); e != nil {
						return e
					}
					continue
				}
				grants := map[string]string{}
				read := "own"
				if in.Name == "reader" || in.Name == "manager" || in.Component == "control" && in.Name == "connector" {
					read = "tenant"
				}
				write := in.Name != "reader" && in.Name != "connector"
				if in.Component == "control" && (in.Name == "preparer" || in.Name == "registrar") {
					// Explicit complementary personas: shared read only, no implicit owner,
					// CRUD, probe, connect or verify. Materials and download remain separate.
					for _, resource := range []string{"sites", "agents", "applications"} {
						grants["tunnel."+resource+".read"] = "tenant"
					}
					if in.Name == "preparer" {
						grants["tunnel.agents.artifact"] = "tenant"
					} else {
						grants["tunnel.agents.credential"] = "tenant"
					}
				} else if in.Component == "control" {
					for _, resource := range []string{"sites", "agents", "applications"} {
						grants["tunnel."+resource+".read"] = read
						if write {
							for _, action := range []string{"create", "update", "delete"} {
								scope := read
								if action == "create" {
									scope = "own"
								}
								grants["tunnel."+resource+"."+action] = scope
							}
						}
					}
					if write {
						grants["tunnel.agents.credential"] = read
						grants["tunnel.agents.artifact"] = read
						grants["tunnel.agents.verify"] = read
						grants["tunnel.applications.probe"] = read
					}
					if write || in.Name == "reader" {
						grants["tunnel.applications.diagnostics"] = read
					}
					if in.Name != "reader" && in.Name != "manager" {
						grants["tunnel.applications.connect"] = read
					}
				} else if in.Name != "connector" {
					grants["projects.read"] = read
					if write {
						for _, action := range []string{"create", "update", "delete"} {
							scope := read
							if action == "create" {
								scope = "own"
							}
							grants["projects."+action] = scope
						}
					}
				}
				if len(grants) > 0 {
					role, e := testfixture.SetPermissions(ctx, db, catalog, tenant, subject, grants)
					if e != nil {
						return e
					}
					if e = db.Model(&role).Update("name", "Business "+in.Name).Error; e != nil {
						return e
					}
				}
			}
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"subject": subject, "bare": false})
	default:
		return errors.New("unknown identity fixture action")
	}
}
