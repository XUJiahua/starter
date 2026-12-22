package tunnel

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/google/uuid"
)

func TestTunnelSchemaAncestryActiveDeviceAndCookieHostConstraints(t *testing.T) {
	db := testutil.Open(t)
	ctx := context.Background()
	if e := migrate.Install(ctx, db); e != nil {
		t.Fatal(e)
	}
	if e := CheckSchema(ctx, db); e != nil {
		t.Fatal(e)
	}
	record := func(title string) Record {
		return Record{ID: uuid.NewString(), TenantID: "alpha", OwnerID: "gva:" + uuid.NewString(), Title: title, Enabled: true, Version: 1, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	}
	site := Site{Record: record("site")}
	if e := db.Create(&site).Error; e != nil {
		t.Fatal(e)
	}
	agent := Agent{Record: record("agent"), SiteID: site.ID, Generation: 1}
	if e := db.Create(&agent).Error; e != nil {
		t.Fatal(e)
	}
	foreign := Agent{Record: record("foreign"), SiteID: site.ID, Generation: 1}
	foreign.TenantID = "beta"
	if e := db.Create(&foreign).Error; e == nil {
		t.Fatal("cross-tenant ancestry accepted")
	}
	duplicate := Agent{Record: record("duplicate"), SiteID: site.ID, Generation: 1}
	if e := db.Create(&duplicate).Error; e == nil {
		t.Fatal("two active agents for one site")
	}
	badEnrollment := enrollment{TokenHash: strings.Repeat("a", 64), TenantID: "alpha", OwnerID: site.OwnerID, SiteID: uuid.NewString(), AgentID: agent.ID, Generation: 1, ExpiresAt: time.Now().Add(time.Minute), CreatedAt: time.Now()}
	if e := db.Create(&badEnrollment).Error; e == nil {
		t.Fatal("wrong-site enrollment accepted")
	}
	first := Application{Record: record("first"), SiteID: site.ID, PublicHost: "edge.example:443", PublicHostname: "edge.example", TargetURL: "http://internal.example"}
	if e := db.Create(&first).Error; e != nil {
		t.Fatal(e)
	}
	second := Application{Record: record("second"), SiteID: site.ID, PublicHost: "edge.example:8443", PublicHostname: "edge.example", TargetURL: "http://other.internal"}
	if e := db.Create(&second).Error; e == nil {
		t.Fatal("same cookie hostname on another port accepted")
	}
	if e := db.Exec("DROP INDEX starter_tunnel_public_hostname").Error; e != nil {
		t.Fatal(e)
	}
	if e := CheckSchema(ctx, db); e == nil {
		t.Fatal("live unique index drift accepted")
	}
}
func TestTunnelPermissionsRequireParentAndIndependentActions(t *testing.T) {
	c := access.CoreCatalog()
	c.Modules = append(c.Modules, Spec)
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	for _, action := range []string{"create", "update", "delete", "connect", "probe"} {
		keys := requiredKeys("applications", action)
		set := map[string]bool{}
		for _, k := range keys {
			set[k] = true
		}
		if !set["tunnel.applications.read"] || !set["tunnel.sites.read"] || !set["tunnel.applications."+action] {
			t.Fatalf("missing action dependency %s", action)
		}
	}
	for _, key := range []string{"tunnel.applications.connect", "tunnel.applications.probe"} {
		p, ok := c.Permission(key)
		if !ok || p.Mode != "read" {
			t.Fatal("connect/probe mode invalid")
		}
	}
	if requiredKeys("applications", "manage") != nil {
		t.Fatal("implicit manage action accepted")
	}
}

func TestTunnelRejectsRealIndexCatalogDrift(t *testing.T) {
	cases := []struct{ name, index, ddl string }{
		{"same name wrong table", "starter_tunnel_agents_scope", "CREATE INDEX starter_tunnel_agents_scope ON starter_tunnel_sites(tenant_id,owner_id,id)"},
		{"wrong key order", "starter_tunnel_apps_scope", "CREATE INDEX starter_tunnel_apps_scope ON starter_tunnel_applications(tenant_id,id,owner_id)"},
		{"descending key", "starter_tunnel_sites_scope", "CREATE INDEX starter_tunnel_sites_scope ON starter_tunnel_sites(tenant_id,owner_id DESC,id)"},
		{"missing uniqueness", "starter_tunnel_active_agent", "CREATE INDEX starter_tunnel_active_agent ON starter_tunnel_agents(site_id) WHERE deleted=FALSE"},
		{"extra predicate", "starter_tunnel_active_agent", "CREATE UNIQUE INDEX starter_tunnel_active_agent ON starter_tunnel_agents(site_id) WHERE deleted=FALSE AND enabled=FALSE"},
		{"credential wrong literal", "starter_tunnel_credential", "CREATE UNIQUE INDEX starter_tunnel_credential ON starter_tunnel_agents(credential_hash) WHERE credential_hash<>'(' AND deleted=FALSE"},
		{"credential missing nonempty", "starter_tunnel_credential", "CREATE UNIQUE INDEX starter_tunnel_credential ON starter_tunnel_agents(credential_hash) WHERE deleted=FALSE"},
		{"credential extra predicate", "starter_tunnel_credential", "CREATE UNIQUE INDEX starter_tunnel_credential ON starter_tunnel_agents(credential_hash) WHERE credential_hash<>'' AND deleted=FALSE AND enabled=FALSE"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := testutil.Open(t)
			ctx := context.Background()
			if e := migrate.Install(ctx, db); e != nil {
				t.Fatal(e)
			}
			if e := CheckSchema(ctx, db); e != nil {
				t.Fatal(e)
			}
			if e := db.Exec("DROP INDEX " + c.index).Error; e != nil {
				t.Fatal(e)
			}
			if e := db.Exec(c.ddl).Error; e != nil {
				t.Fatal(e)
			}
			if e := CheckSchema(ctx, db); e == nil {
				t.Fatal("drift accepted")
			}
		})
	}
}
