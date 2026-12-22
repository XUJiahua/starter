// Package modules is the reviewed static production wiring. Adding a generated
// directory does not enable it; config validation and this registry are explicit.
package modules

import (
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/modules/workorders"
	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func Register(group *gin.RouterGroup, db *gorm.DB, names []string) error {
	routes, err := Routes(db, names)
	if err != nil {
		return err
	}
	routecontract.Register(group, routes)
	return nil
}
func Routes(db *gorm.DB, names []string) ([]routecontract.Route, error) {
	routes := []routecontract.Route{}
	seen := map[string]bool{}
	for _, name := range names {
		if name != "workorders" || seen[name] {
			return nil, fmt.Errorf("unknown or duplicate starter module: %s", name)
		}
		seen[name] = true
	}
	for _, name := range names {
		before := len(routes)
		switch name {
		case "workorders":
			routes = append(routes, workorders.Routes(workorders.New(db))...)
		}
		if len(routes) == before {
			return nil, fmt.Errorf("enabled module has no registered routes: %s", name)
		}
	}
	return routes, routecontract.Validate(routes)
}

// Catalog is the same compiled directory used by HTTP, CLI and generated-module
// membership impact checks. Installing a module must explicitly register its Spec.
func Catalog() access.Catalog {
	catalog := access.CoreCatalog()
	catalog.Modules = append(catalog.Modules, workorders.Spec, tunnel.Spec)
	return catalog
}
