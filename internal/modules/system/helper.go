package system

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"delivery-backend/pkg/middleware"
)

func resolveSystemBranchScope(c *gin.Context) (*middleware.BranchScope, *uuid.UUID, error) {
	scope, err := middleware.ResolveBranchScope(c)
	if err != nil {
		return nil, nil, err
	}
	if scope.IsGlobal {
		return scope, nil, nil
	}
	return scope, scope.BranchID, nil
}
