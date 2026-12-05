package ticket

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestTicket_BranchScopePointerAssertionAndUploadMagic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := NewModule(db, nil, nil)

	branchA := uuid.New()
	branchB := uuid.New()
	tA := SupportTicket{ID: uuid.New(), TicketNumber: "TCK-1", Subject: "A", Category: "OPS", Description: "A", BranchID: &branchA}
	tB := SupportTicket{ID: uuid.New(), TicketNumber: "TCK-2", Subject: "B", Category: "OPS", Description: "B", BranchID: &branchB}
	_ = db.Create(&tA).Error
	_ = db.Create(&tB).Error

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("admin_role", "SUPERVISOR")
		c.Set("branch_id", &branchA) // *uuid.UUID matching auth.go
		c.Next()
	})
	mod.RegisterRoutes(r.Group("/api/v1"))

	// 1a. GET /tickets returns ONLY branchA tickets (proves *uuid.UUID branch_id works)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tickets", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []SupportTicket `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(listResp.Data) != 1 || listResp.Data[0].ID != tA.ID {
		t.Fatalf("expected only branchA ticket, got %+v", listResp.Data)
	}

	// 1b. GET /tickets?branch_id=branchB returns 403 for branchA supervisor
	crossReq := httptest.NewRequest(http.MethodGet, "/api/v1/tickets?branch_id="+branchB.String(), nil)
	crossRec := httptest.NewRecorder()
	r.ServeHTTP(crossRec, crossReq)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch list, got %d: %s", crossRec.Code, crossRec.Body.String())
	}

	// 2. PUT /tickets/:id on branchB ticket returns 403
	upReq := httptest.NewRequest(http.MethodPut, "/api/v1/tickets/"+tB.ID.String(), bytes.NewBufferString(`{"status":"CLOSED"}`))
	upReq.Header.Set("Content-Type", "application/json")
	upRec := httptest.NewRecorder()
	r.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-branch update, got %d", upRec.Code)
	}

	// 3. UploadAttachment rejects HTML disguised as .jpg
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "evil.jpg")
	_, _ = fw.Write([]byte("<html><script>alert(1)</script></html>"))
	_ = mw.Close()

	fReq := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/upload-attachment", &body)
	fReq.Header.Set("Content-Type", mw.FormDataContentType())
	fRec := httptest.NewRecorder()
	r.ServeHTTP(fRec, fReq)
	if fRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for spoofed image magic bytes, got %d", fRec.Code)
	}
}
