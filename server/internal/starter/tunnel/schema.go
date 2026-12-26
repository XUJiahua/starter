package tunnel

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"gorm.io/gorm"
)

var ErrSchema = errors.New("tunnel offline schema/grants check failed")
var schemaColumns = map[string][]string{
	"starter_tunnel_agent_catalog":      {"id", "revision", "digest", "manifest", "updated_at"},
	"starter_tunnel_health_capacity":    {"id"},
	"starter_tunnel_health_profiles":    {"application_id", "tenant_id", "site_id", "owner_id", "enabled", "method", "path", "expected_status", "routing_revision", "version", "updated_at"},
	"starter_tunnel_health_delegations": {"id", "application_id", "tenant_id", "site_id", "owner_id", "actor_account_id", "profile_version", "routing_revision", "required_keys_version", "authority_version", "state", "version", "created_at", "updated_at", "last_run_at", "last_run_state", "last_run_code", "last_sample_at", "last_history_stored"},
	"starter_tunnel_health_samples":     {"id", "application_id", "tenant_id", "site_id", "profile_version", "routing_revision", "observed_at", "online", "reachable", "healthy", "http_status", "latency_ms", "code", "stage", "request_id"},
	"starter_tunnel_entries":            {"id", "public_host", "public_hostname", "base_profile", "routes", "profile", "enabled", "version"},
	"starter_tunnel_setups":             {"id", "tenant_id", "owner_id", "request_id", "input_hash", "site_id", "agent_id", "application_id", "version", "created_at", "updated_at"},
	"starter_tunnel_agent_approvals":    {"agent_id", "tenant_id", "owner_id", "site_id", "generation", "site_revision", "config_hash", "targets_hash", "build_id", "source_hash", "source_revision", "capability", "approved", "approved_by", "authority_version", "version", "approved_at", "updated_at", "catalog_revision"},
	"starter_tunnel_sites":              {"id", "tenant_id", "owner_id", "title", "enabled", "deleted", "version", "safety_revision", "created_at", "updated_at"},
	"starter_tunnel_agents":             {"id", "tenant_id", "owner_id", "site_id", "title", "enabled", "deleted", "generation", "credential_hash", "version", "created_at", "updated_at"},
	"starter_tunnel_applications":       {"id", "tenant_id", "owner_id", "site_id", "title", "slug", "public_host", "public_hostname", "target_url", "shared", "entry_id", "enabled", "deleted", "version", "routing_revision", "created_at", "updated_at"},
	"starter_tunnel_enrollments":        {"token_hash", "tenant_id", "owner_id", "site_id", "agent_id", "generation", "consumed", "expires_at", "created_at"},
	"starter_tunnel_tickets":            {"page_revision", "token_hash", "tenant_id", "owner_id", "application_id", "application_version", "public_host", "session_kind", "session_reference", "session_cipher", "session_expires_at", "consumed", "expires_at", "created_at"},
	"starter_tunnel_sessions":           {"token_hash", "tenant_id", "owner_id", "application_id", "application_version", "public_host", "session_kind", "session_reference", "session_cipher", "session_expires_at", "expires_at", "created_at"},
	"starter_tunnel_logout_pending":     {"state_hash", "gateway_session_hash", "application_id", "application_version", "public_host", "tenant_id", "owner_id", "created_at", "issued_at", "expires_at", "consumed_at", "consumed_token"},
}

type indexExpectation struct {
	table, keys, predicate string
	unique                 bool
}

var schemaIndexes = map[string]indexExpectation{
	"starter_tunnel_active_slug":              {"starter_tunnel_applications", "slug", "slug<>''anddeleted=false", true},
	"starter_tunnel_managed_origin":           {"starter_tunnel_applications", "public_hostname", "slug<>''", true},
	"starter_tunnel_slug_history":             {"starter_tunnel_applications", "slug,updated_at", "", false},
	"starter_tunnel_health_active_delegation": {"starter_tunnel_health_delegations", "application_id", "state='active'", true},
	"starter_tunnel_health_delegation_scan":   {"starter_tunnel_health_delegations", "state,id", "", false},
	"starter_tunnel_health_sample_expiry":     {"starter_tunnel_health_samples", "observed_at,id", "", false},
	"starter_tunnel_health_sample_app_time":   {"starter_tunnel_health_samples", "tenant_id,application_id,observed_at,id", "", false},
	"starter_tunnel_agent_approval_scope":     {"starter_tunnel_agent_approvals", "tenant_id,owner_id,agent_id", "", false},
	"starter_tunnel_application_ancestry":     {"starter_tunnel_applications", "tenant_id,site_id,id", "", true},
	"starter_tunnel_entry_application":        {"starter_tunnel_applications", "entry_id", "entry_idisnotnullanddeleted=falseandshared=false", true},
	"starter_tunnel_setup_scope":              {"starter_tunnel_setups", "tenant_id,owner_id,id", "", false},
	"starter_tunnel_sites_scope":              {"starter_tunnel_sites", "tenant_id,owner_id,id", "", false},
	"starter_tunnel_agents_scope":             {"starter_tunnel_agents", "tenant_id,owner_id,id", "", false},
	"starter_tunnel_apps_scope":               {"starter_tunnel_applications", "tenant_id,owner_id,id", "", false},
	"starter_tunnel_active_agent":             {"starter_tunnel_agents", "site_id", "deleted=false", true},
	"starter_tunnel_public_hostname":          {"starter_tunnel_applications", "public_hostname", "deleted=falseandshared=false", true},
	"starter_tunnel_shared_tenant":            {"starter_tunnel_applications", "entry_id,tenant_id", "deleted=falseandshared=true", true},
	"starter_tunnel_credential":               {"starter_tunnel_agents", "credential_hash", "credential_hash<>''anddeleted=false", true},
	"starter_tunnel_logout_pending_expiry":    {"starter_tunnel_logout_pending", "expires_at", "", false},
	"starter_tunnel_logout_pending_gateway":   {"starter_tunnel_logout_pending", "gateway_session_hash,application_id,public_host", "consumed_atisnull", true},
}

// CheckSchema inspects the offline migration and grants without starting any workers.
func CheckSchema(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return ErrSchema
	}
	if db.Dialector.Name() == "postgres" {
		var allowed bool
		if e := db.WithContext(ctx).Raw("SELECT has_function_privilege(current_user, ?, 'EXECUTE')", quotaLockFunction).Scan(&allowed).Error; e != nil || !allowed {
			return ErrSchema
		}
	}
	for table, columns := range schemaColumns {
		if db.Dialector.Name() == "postgres" {
			privileges := []string{"SELECT", "INSERT", "UPDATE"}
			switch table {
			case "starter_tunnel_entries", "starter_tunnel_agent_catalog":
				privileges = []string{"SELECT"}
			case "starter_tunnel_health_capacity":
				privileges = []string{"SELECT"}
				var lockable bool
				if e := db.WithContext(ctx).Raw("SELECT has_column_privilege(current_user, CAST(? AS regclass), 'id', 'UPDATE')", table).Scan(&lockable).Error; e != nil || !lockable {
					return ErrSchema
				}
			case "starter_tunnel_health_samples":
				privileges = []string{"SELECT", "INSERT", "DELETE"}
			case "starter_tunnel_enrollments", "starter_tunnel_tickets", "starter_tunnel_sessions", "starter_tunnel_logout_pending":
				privileges = append(privileges, "DELETE")
			}
			// PostgreSQL comma privilege lists mean ANY privilege, not ALL. Check each.
			for _, privilege := range privileges {
				var allowed bool
				if e := db.WithContext(ctx).Raw("SELECT has_table_privilege(current_user, CAST(? AS regclass), ?)", table, privilege).Scan(&allowed).Error; e != nil || !allowed {
					return ErrSchema
				}
			}
		}
		rows, e := db.WithContext(ctx).Raw("SELECT " + strings.Join(columns, ",") + " FROM " + table + " LIMIT 0").Rows()
		if e != nil {
			return ErrSchema
		}
		rows.Close()
	}
	if _, err := readAgentCatalog(db.WithContext(ctx), false); err != nil {
		return ErrSchema
	}
	var capacity int64
	if err := db.WithContext(ctx).Table("starter_tunnel_health_capacity").Where("id=1").Count(&capacity).Error; err != nil || capacity != 1 {
		return ErrSchema
	}
	for name, want := range schemaIndexes {
		if !checkIndex(ctx, db, name, want) {
			return ErrSchema
		}
	}
	return nil
}

// Only normalize the finite predicates emitted by this migration, not arbitrary
// SQL. Any extra condition/operator/expression is an exact-comparison failure.
var indexWhere = regexp.MustCompile(`(?i)\bWHERE\b`)

func normalizedPredicate(s string) string {
	var out strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			out.WriteByte(c)
			if c == quote {
				if i+1 < len(s) && s[i+1] == quote {
					i++
					out.WriteByte(s[i])
				} else {
					quote = 0
				}
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			out.WriteByte(c)
			continue
		}
		if i+6 <= len(s) && strings.EqualFold(s[i:i+6], "::text") {
			i += 5
			continue
		}
		switch c {
		case '(', ')', ' ', '\n', '\t', '\r':
			continue
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out.WriteByte(c)
	}
	return out.String()
}
func checkIndex(ctx context.Context, db *gorm.DB, name string, want indexExpectation) bool {
	switch db.Dialector.Name() {
	case "postgres":
		var actual struct {
			TableName, Keys, Predicate, Method string
			IsUnique, Valid, NoInclude         bool
		}
		e := db.WithContext(ctx).Raw(`SELECT t.relname AS table_name,i.indisunique AS is_unique,
   (i.indisvalid AND i.indisready) AS valid,am.amname AS method,
   COALESCE(pg_get_expr(i.indpred,i.indrelid,true),'') AS predicate,
   array_to_string(ARRAY(SELECT a.attname FROM unnest(i.indkey) WITH ORDINALITY AS k(attnum,ord)
    JOIN pg_attribute a ON a.attrelid=i.indrelid AND a.attnum=k.attnum
    WHERE k.ord<=i.indnkeyatts ORDER BY k.ord),',') AS keys,
   (i.indnatts=i.indnkeyatts) AS no_include
   FROM pg_index i JOIN pg_class idx ON idx.oid=i.indexrelid
   JOIN pg_namespace ns ON ns.oid=idx.relnamespace
   JOIN pg_class t ON t.oid=i.indrelid JOIN pg_namespace tn ON tn.oid=t.relnamespace
   JOIN pg_am am ON am.oid=idx.relam
   WHERE ns.nspname=current_schema() AND tn.nspname=current_schema() AND idx.relname=?`, name).Scan(&actual).Error
		if e != nil || actual.TableName != want.table || actual.Keys != want.keys || actual.IsUnique != want.unique || !actual.Valid || !actual.NoInclude || actual.Method != "btree" || normalizedPredicate(actual.Predicate) != want.predicate {
			return false
		}
		// Reject DESC or nondefault NULL ordering as well as expression keys.
		var options []struct{ Option int }
		if e = db.WithContext(ctx).Raw(`SELECT unnest(i.indoption)::int AS option FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema() AND c.relname=?`, name).Scan(&options).Error; e != nil {
			return false
		}
		for _, o := range options {
			if o.Option != 0 {
				return false
			}
		}
		return true
	case "sqlite":
		var master struct{ TableName, SQL string }
		if e := db.WithContext(ctx).Raw("SELECT tbl_name AS table_name,sql FROM sqlite_master WHERE type='index' AND name=?", name).Scan(&master).Error; e != nil || master.TableName != want.table {
			return false
		}
		var list []struct {
			Name            string
			Unique, Partial int
		}
		if e := db.WithContext(ctx).Raw("PRAGMA index_list('" + want.table + "')").Scan(&list).Error; e != nil {
			return false
		}
		found := false
		for _, v := range list {
			if v.Name == name {
				found = true
				if (v.Unique == 1) != want.unique || (v.Partial == 1) != (want.predicate != "") {
					return false
				}
			}
		}
		if !found {
			return false
		}
		var keys []struct {
			Seqno, Cid, Desc, Key int
			Name, Coll            string
		}
		if e := db.WithContext(ctx).Raw("PRAGMA index_xinfo('" + name + "')").Scan(&keys).Error; e != nil {
			return false
		}
		names := []string{}
		for _, k := range keys {
			if k.Key == 1 {
				if k.Cid < 0 || k.Desc != 0 || k.Coll != "BINARY" {
					return false
				}
				names = append(names, k.Name)
			}
		}
		if strings.Join(names, ",") != want.keys {
			return false
		}
		predicate := ""
		if at := indexWhere.FindStringIndex(master.SQL); at != nil {
			predicate = master.SQL[at[1]:]
		}
		return normalizedPredicate(predicate) == want.predicate
	}
	return false
}
