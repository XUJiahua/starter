package acceptance_test

import (
	"github.com/XUJiahua/starter/server/internal/starter/acceptance"
	"github.com/XUJiahua/starter/server/internal/starter/modulecontract"
	"github.com/XUJiahua/starter/server/internal/starter/modules/workorders"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"testing"
)

func TestWorkordersContract(t *testing.T) {
	m, err := modulecontract.Read("../../../../contracts/modules/workorders.json")
	if err != nil {
		t.Fatal(err)
	}
	acceptance.Run(t, m, func(g *gin.RouterGroup, db *gorm.DB) { workorders.Register(g, workorders.New(db)) })
}

func TestWorkordersRolePolicy(t *testing.T) {
	m, err := modulecontract.Read("../../../../contracts/modules/workorders.json")
	if err != nil {
		t.Fatal(err)
	}
	acceptance.RunRolePolicy(t, m, func(g *gin.RouterGroup, db *gorm.DB) { workorders.Register(g, workorders.New(db)) }, func(db *gorm.DB) any { return workorders.New(db) })
}

func TestWorkordersQueryPolicy(t *testing.T) {
	m, err := modulecontract.Read("../../../../contracts/modules/workorders.json")
	if err != nil {
		t.Fatal(err)
	}
	acceptance.RunQuery(t, m, func(g *gin.RouterGroup, db *gorm.DB) { workorders.Register(g, workorders.New(db)) }, func(db *gorm.DB) any { return workorders.New(db) })
}
