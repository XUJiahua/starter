// Package modules is the reviewed static production wiring. Adding a generated
// directory does not enable it. No manifest is loaded at runtime.
package modules

import (
	"fmt"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/modules/workorders"
	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Register the generated spec, record and authenticated routes together.
// Enabling a module at deployment remains separate from installing it.
var installed = []declaration{
	crud(workorders.Spec, workorders.Record{}, workorders.New, workorders.WorkspaceRoutes),
}

type declaration struct {
	spec   access.ModuleSpec
	table  string
	routes func(*gorm.DB) []routecontract.Route
}

func crud[S any](spec access.ModuleSpec, record interface{ TableName() string }, newService func(*gorm.DB) *S, routes func(*S) []routecontract.Route) declaration {
	return declaration{spec, record.TableName(), func(db *gorm.DB) []routecontract.Route {
		if routes == nil {
			return nil
		}
		return routes(newService(db))
	}}
}

func Names() []string {
	names := make([]string, 0, len(installed))
	for _, m := range installed {
		names = append(names, m.spec.ID)
	}
	return names
}

// Tables returns the CRUD relations that require SELECT/INSERT/UPDATE/DELETE.
// Name and table come from compiled code, never a config-derived SQL identifier.
func Tables(names []string) ([]string, error) {
	selected, err := resolve(names)
	if err != nil {
		return nil, err
	}
	tables := make([]string, 0, len(selected))
	for _, m := range selected {
		tables = append(tables, m.table)
	}
	return tables, nil
}

func resolve(names []string) ([]declaration, error) {
	available := map[string]declaration{}
	for _, m := range installed {
		if _, ok := available[m.spec.ID]; ok || m.spec.ID == "" || m.table != "starter_"+m.spec.ID {
			return nil, fmt.Errorf("invalid starter declaration: %s", m.spec.ID)
		}
		available[m.spec.ID] = m
	}
	selected := make([]declaration, 0, len(names))
	for _, name := range names {
		m, ok := available[name]
		if !ok {
			return nil, fmt.Errorf("unknown or duplicate starter module: %s", name)
		}
		selected = append(selected, m)
		delete(available, name)
	}
	return selected, nil
}

func Register(group *gin.RouterGroup, db *gorm.DB, names []string) error {
	routes, err := Routes(db, names)
	if err != nil {
		return err
	}
	routecontract.Register(group, routes)
	return nil
}

func Routes(db *gorm.DB, names []string) ([]routecontract.Route, error) {
	selected, err := resolve(names)
	if err != nil {
		return nil, err
	}
	var routes []routecontract.Route
	for _, m := range selected {
		current := m.routes(db)
		if len(current) == 0 {
			return nil, fmt.Errorf("enabled module has no registered routes: %s", m.spec.ID)
		}
		prefix := "/tenants/:tenantID/" + m.spec.ID
		for _, route := range current {
			if route.Path != prefix && !strings.HasPrefix(route.Path, prefix+"/") {
				return nil, fmt.Errorf("route outside starter module: %s", m.spec.ID)
			}
		}
		routes = append(routes, current...)
	}
	return routes, routecontract.Validate(routes)
}

// Catalog includes installed permissions even for disabled modules, so grant
// checks and lifecycle protections see complete matrices.
func Catalog() access.Catalog {
	catalog := access.CoreCatalog()
	for _, m := range installed {
		catalog.Modules = append(catalog.Modules, m.spec)
	}
	catalog.Modules = append(catalog.Modules, tunnel.Spec)
	return catalog
}
