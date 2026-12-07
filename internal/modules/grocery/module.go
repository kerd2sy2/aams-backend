package grocery

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct {
	Handler *GroceryHandler
	Service GroceryService
	Repo    GroceryRepository
}

func NewModule(db *gorm.DB, storage ...StorageProvider) *Module {
	repo := NewGroceryRepository(db)
	var st StorageProvider
	if len(storage) > 0 {
		st = storage[0]
	}
	svc := NewGroceryService(repo, st)
	h := NewGroceryHandler(svc)
	return &Module{
		Handler: h,
		Service: svc,
		Repo:    repo,
	}
}

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	g := rg.Group("/grocery")
	g.Use(RequireGroceryPermission(false))
	{
		g.GET("", m.Handler.List)
		g.POST("", m.Handler.Create)
		g.PUT("/:id", RequireGroceryPermission(true), m.Handler.Update)
		g.DELETE("/:id", RequireGroceryPermission(true), m.Handler.Delete)
	}
}
