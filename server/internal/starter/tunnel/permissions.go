package tunnel

import "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"

var Spec = permissionSpec()

func permissionSpec() access.ModuleSpec {
	spec := access.ModuleSpec{ID: "tunnel"}
	for _, resource := range []string{"sites", "agents", "applications"} {
		read := "tunnel." + resource + ".read"
		for _, verb := range []string{"read", "create", "update", "delete"} {
			key := "tunnel." + resource + "." + verb
			mode := "write"
			ranges := []string{"own", "tenant"}
			required := []string{read, key}
			if verb == "read" {
				mode = "read"
				required = []string{read}
			}
			if verb == "create" {
				ranges = []string{"own"}
			}
			if resource != "sites" {
				required = append(required, "tunnel.sites.read")
			}
			spec.Permissions = append(spec.Permissions, access.Permission{Key: key, Mode: mode, Ranges: ranges})
			spec.Actions = append(spec.Actions, access.Action{Name: resource + "." + verb, Required: required})
		}
	}
	for _, extra := range []struct{ resource, verb, mode string }{{"agents", "credential", "write"}, {"agents", "artifact", "read"}, {"agents", "verify", "write"}, {"applications", "connect", "read"}, {"applications", "probe", "read"}, {"applications", "diagnostics", "read"}} {
		key := "tunnel." + extra.resource + "." + extra.verb
		spec.Permissions = append(spec.Permissions, access.Permission{Key: key, Mode: extra.mode, Ranges: []string{"own", "tenant"}})
		required := []string{"tunnel." + extra.resource + ".read", "tunnel.sites.read", key}
		if extra.verb == "verify" {
			required = append(required, "tunnel.applications.read", "tunnel.applications.probe")
		}
		spec.Actions = append(spec.Actions, access.Action{Name: extra.resource + "." + extra.verb, Required: required})
	}
	spec.Actions = append(spec.Actions, access.Action{Name: "agents.unapprove", Required: []string{"tunnel.agents.read", "tunnel.sites.read", "tunnel.agents.verify"}})
	for _, action := range []struct{ verb, mode string }{{"configure", "write"}, {"check", "read"}, {"history", "read"}, {"schedule", "write"}} {
		key := "tunnel.applications.health." + action.verb
		spec.Permissions = append(spec.Permissions, access.Permission{Key: key, Mode: action.mode, Ranges: []string{"own", "tenant"}})
		required := []string{"tunnel.sites.read", "tunnel.applications.read", key}
		if action.verb == "schedule" {
			required = append(required, "tunnel.applications.health.check")
		}
		spec.Actions = append(spec.Actions, access.Action{Name: "applications.health." + action.verb, Required: required})
	}
	// Navigation summary only: this introduces no tunnel.read permission and
	// grants no connect/manage action. The compiled frontend uses its existing
	// dataReadable entry with the same sites.read dependency.
	spec.Actions = append(spec.Actions, access.Action{Name: "read", Required: []string{"tunnel.sites.read"}})
	return spec
}
func requiredKeys(resource, action string) []string {
	for _, a := range Spec.Actions {
		if a.Name == resource+"."+action {
			return append([]string(nil), a.Required...)
		}
	}
	return nil
}
