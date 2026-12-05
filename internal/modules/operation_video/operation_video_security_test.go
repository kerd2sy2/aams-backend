package operation_video

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestOperationVideo_FailClosedAndCrossBranchIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&OperationVideo{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	mod := NewModule(db, t.TempDir())

	branchA := uuid.New()
	branchB := uuid.New()
	vidB := OperationVideo{ID: uuid.New(), BranchID: &branchB, OrderNumber: "ORD-B", VideoURL: "/api/v1/operation-videos/x/stream"}
	_ = db.Create(&vidB).Error

	for _, tc := range []struct {
		name       string
		method     string
		path       string
		body       string
		role       string
		branchID   *uuid.UUID
		wantStatus int
	}{
		{
			name:       "unassigned supervisor fails closed on list",
			method:     http.MethodGet,
			path:       "/api/v1/operation-videos",
			role:       "SUPERVISOR",
			branchID:   nil,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "supervisor A cannot patch branch B video",
			method:     http.MethodPatch,
			path:       "/api/v1/operation-videos/" + vidB.ID.String(),
			body:       `{"notes":"tampered"}`,
			role:       "SUPERVISOR",
			branchID:   &branchA,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "supervisor A cannot stream branch B video",
			method:     http.MethodGet,
			path:       "/api/v1/operation-videos/" + vidB.ID.String() + "/stream",
			role:       "SUPERVISOR",
			branchID:   &branchA,
			wantStatus: http.StatusForbidden,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Set("admin_role", tc.role)
				if tc.branchID != nil {
					c.Set("branch_id", tc.branchID)
				}
				c.Next()
			})
			mod.RegisterRoutes(r.Group("/api/v1"))

			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}

	// Upload rejects fake .mp4 magic bytes
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("admin_role", "DRIVER")
		c.Set("is_employee", true)
		c.Set("branch_id", &branchA)
		c.Set("employee_id", uuid.New())
		c.Next()
	})
	mod.RegisterRoutes(r.Group("/api/v1"))

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("video", "fake.mp4")
	_, _ = fw.Write([]byte("not an mp4 file at all"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/operation-videos/upload", &body)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	r.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for fake mp4 magic bytes, got %d", upRec.Code)
	}
}
