package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/attachments"
	"github.com/XUJiahua/starter/server/internal/starter/identity"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type attachmentFixture struct {
	*adminFixture
	engine           *gin.Engine
	subjects, tokens []string
	records          []attachments.Record
}

func attachmentSetup(t *testing.T) *attachmentFixture {
	t.Helper()
	base := newAdminFixture(t, false)
	suiteConfig.Starter.Projects = true
	suiteConfig.Starter.Attachments = true
	f := &attachmentFixture{adminFixture: base, subjects: []string{base.subject}, tokens: []string{base.token}}
	for i := 2; i <= 5; i++ {
		uid := uuid.New()
		mustAdmin(t, insertFixtureUser(f.db, uint(i), uid.String(), 1))
		token, e := issueToken(f.db, uint(i), uid)
		mustAdmin(t, e)
		f.subjects = append(f.subjects, "gva:"+uid.String())
		f.tokens = append(f.tokens, token)
	}
	_, e := testfixture.Bootstrap(context.Background(), f.db, modules.Catalog(), "alpha", []testfixture.MemberInput{{Subject: f.subjects[0], Enabled: true, RoleRead: "own", RoleWrite: "own"}, {Subject: f.subjects[1], Enabled: true, RoleRead: "own", RoleWrite: "own"}, {Subject: f.subjects[2], Enabled: true, RoleRead: "tenant", RoleWrite: "none"}, {Subject: f.subjects[4], Enabled: true, RoleRead: "none", RoleWrite: "none"}}, f.subjects[:3])
	mustAdmin(t, e)
	_, e = testfixture.Bootstrap(context.Background(), f.db, modules.Catalog(), "beta", []testfixture.MemberInput{{Subject: f.subjects[0], Enabled: true, RoleRead: "own", RoleWrite: "own"}}, f.subjects[:1])
	mustAdmin(t, e)
	mustAdmin(t, platformFixtureGrant(context.Background(), f.db, f.subjects[3], true))
	s := attachments.New(f.db)
	for _, item := range []struct {
		user               int
		tenant, name, data string
	}{{0, "alpha", "private.html", "<script>private</script>"}, {1, "alpha", "peer.txt", "peer-only"}, {0, "beta", "beta.txt", "foreign-tenant"}} {
		p := identity.Principal{Subject: f.subjects[item.user]}
		row, e := s.Upload(identity.WithPrincipal(context.Background(), p), item.tenant, item.name, []byte(item.data))
		mustAdmin(t, e)
		f.records = append(f.records, row)
	}
	f.engine = Routers()
	return f
}
func attachmentPath(tenant, id string) string {
	path := "/starter/tenants/" + tenant + "/attachments"
	if id != "" {
		path += "/" + id
	}
	return path
}
func (f *attachmentFixture) call(t *testing.T, user int, method, path, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if user >= 0 {
		r.Header.Set("x-token", f.tokens[user])
	}
	r.Header.Set("x-owner-id", f.subjects[1])
	r.Header.Set("x-tenant-id", "beta")
	r.Header.Set("x-role", "admin")
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s want %d got %d: %s", method, path, status, w.Code, w.Body.String())
	}
	return w
}
func (f *attachmentFixture) upload(t *testing.T, user int, name string, data []byte, extra string, status int) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, e := writer.CreateFormFile("file", name)
	mustAdmin(t, e)
	_, e = part.Write(data)
	mustAdmin(t, e)
	if extra != "" {
		mustAdmin(t, writer.WriteField(extra, "forged"))
	}
	mustAdmin(t, writer.Close())
	r := httptest.NewRequest("POST", attachmentPath("alpha", ""), &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	if user >= 0 {
		r.Header.Set("x-token", f.tokens[user])
	}
	r.Header.Set("x-tenant-id", "beta")
	r.Header.Set("x-owner-id", f.subjects[1])
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("upload %q want %d got %d: %s", name, status, w.Code, w.Body.String())
	}
	return w
}
func attachmentData(t *testing.T, w *httptest.ResponseRecorder, out interface{}) {
	t.Helper()
	var env struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	mustAdmin(t, json.Unmarshal(w.Body.Bytes(), &env))
	if env.Code != 0 {
		t.Fatalf("error envelope: %s", w.Body.String())
	}
	mustAdmin(t, json.Unmarshal(env.Data, out))
}
func TestAttachmentPolicyMatrix(t *testing.T) {
	names := []string{"anonymous", "missing_adapter", "owner_scope", "tenant_list", "foreign_tenant", "peer_owner", "readonly_download", "readonly_writes", "platform_no_bypass", "manager_no_bypass", "server_ownership", "multipart_fields", "unsafe_names", "empty", "oversize", "exact_limit", "unicode_name", "rename_version", "delete_content", "live_revoke", "audit_rollback", "corrupt_blob", "ambient_cookie", "live_accounts", "external_no_fallback", "pagination", "strict_DTO", "disabled_feature", "malformed_upload", "metadata_only", "range_revoke", "stale_delete"}
	for i, name := range names {
		t.Run(fmt.Sprintf("%02d_%s", i+1, name), func(t *testing.T) {
			f := attachmentSetup(t)
			a := f.records[0]
			path := attachmentPath("alpha", a.ID)
			switch i + 1 {
			case 1:
				f.call(t, -1, "GET", path+"/content", "", 401)
				f.call(t, -1, "GET", path+"/preview", "", 401)
				f.upload(t, -1, "x.txt", []byte("x"), "", 401)
			case 2:
				naked := gin.New()
				attachments.Register(naked.Group("/starter"), attachments.New(f.db))
				f.engine = naked
				f.call(t, -1, "GET", path, "", 401)
			case 3:
				var rows []attachments.Record
				attachmentData(t, f.call(t, 0, "GET", attachmentPath("alpha", ""), "", 200), &rows)
				if len(rows) != 1 || rows[0].ID != a.ID {
					t.Fatal("owner scope leaked")
				}
			case 4:
				var rows []attachments.Record
				attachmentData(t, f.call(t, 2, "GET", attachmentPath("alpha", ""), "", 200), &rows)
				if len(rows) != 2 {
					t.Fatal("tenant reader scope incorrect")
				}
				for _, r := range rows {
					if r.TenantID != "alpha" {
						t.Fatal("cross-tenant list")
					}
				}
			case 5:
				for _, suffix := range []string{"", "/content", "/preview"} {
					f.call(t, 0, "GET", attachmentPath("beta", a.ID)+suffix, "", 404)
				}
			case 6:
				for _, suffix := range []string{"", "/content", "/preview"} {
					f.call(t, 0, "GET", attachmentPath("alpha", f.records[1].ID)+suffix, "", 404)
				}
				f.call(t, 0, "PATCH", attachmentPath("alpha", f.records[1].ID), `{"name":"stolen","version":1}`, 404)
			case 7:
				w := f.call(t, 2, "GET", path+"/content", "", 200)
				if w.Body.String() != "<script>private</script>" || w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || w.Header().Get("Content-Security-Policy") == "" {
					t.Fatal("unsafe/corrupt download")
				}
				// HTML bytes are never previewed inline; the download stays the only way to read them.
				if w := f.call(t, 2, "GET", path+"/preview", "", 400); strings.Contains(w.Body.String(), "<script>") || strings.Contains(w.Header().Get("Content-Disposition"), "inline") {
					t.Fatal("unsafe inline preview")
				}
			case 8:
				f.upload(t, 2, "x", []byte("x"), "", 403)
				f.call(t, 2, "PATCH", path, `{"name":"x","version":1}`, 403)
				f.call(t, 2, "DELETE", path, `{"version":1}`, 403)
			case 9:
				f.call(t, 3, "GET", path+"/content", "", 403)
				f.call(t, 3, "GET", path+"/preview", "", 403)
			case 10:
				f.call(t, 4, "GET", attachmentPath("alpha", ""), "", 403)
			case 11:
				var row attachments.Record
				attachmentData(t, f.upload(t, 0, "new.txt", []byte("new"), "", 200), &row)
				if row.OwnerID != f.subjects[0] || row.TenantID != "alpha" || row.Version != 1 || row.SHA256 != attachments.Digest([]byte("new")) {
					t.Fatal("client-controlled ownership/integrity")
				}
				// A PNG named like text previews by its bytes, inline, with scripts sandboxed.
				var image attachments.Record
				png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
				attachmentData(t, f.upload(t, 0, "picture.txt", png, "", 200), &image)
				w := f.call(t, 0, "GET", attachmentPath("alpha", image.ID)+"/preview", "", 200)
				if w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") || !strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Body.String() != string(png) {
					t.Fatal("image preview headers", w.Header())
				}
			case 12:
				for _, field := range []string{"ownerId", "tenantId", "id"} {
					f.upload(t, 0, "x", []byte("x"), field, 400)
				}
			case 13:
				for _, name := range []string{"../bad.txt", "a\\b.txt", ".", "..", " bad.txt "} {
					f.upload(t, 0, name, []byte("x"), "", 400)
				}
				f.call(t, 0, "PATCH", path, `{"name":"../x","version":1}`, 400)
			case 14:
				f.upload(t, 0, "empty", nil, "", 400)
			case 15:
				f.upload(t, 0, "large", bytes.Repeat([]byte("x"), attachments.MaxBytes+1), "", 413)
			case 16:
				f.upload(t, 0, "limit", bytes.Repeat([]byte("x"), attachments.MaxBytes), "", 200)
			case 17:
				var row attachments.Record
				attachmentData(t, f.upload(t, 0, "项目计划.txt", []byte("unicode"), "", 200), &row)
				w := f.call(t, 0, "GET", attachmentPath("alpha", row.ID)+"/content", "", 200)
				if !strings.Contains(w.Header().Get("Content-Disposition"), "filename*") {
					t.Fatal("Unicode filename not encoded")
				}
			case 18:
				f.call(t, 0, "PATCH", path, `{"name":"renamed.txt","version":1}`, 200)
				f.call(t, 0, "PATCH", path, `{"name":"stale.txt","version":1}`, 409)
			case 19:
				f.call(t, 0, "DELETE", path, `{"version":1}`, 200)
				f.call(t, 0, "GET", path+"/content", "", 404)
				var row attachments.Record
				mustAdmin(t, f.db.Where("id = ?", a.ID).Take(&row).Error)
				if row.DeletedAt == nil || row.Version != 2 {
					t.Fatal("missing tombstone")
				}
				var count int64
				mustAdmin(t, f.db.Model(&attachments.Blob{}).Where("attachment_id = ?", a.ID).Count(&count).Error)
				if count != 0 {
					t.Fatal("deleted content retained")
				}
			case 20:
				mustAdmin(t, testfixture.SetCRUD(context.Background(), f.db, modules.Catalog(), "alpha", f.subjects[0], "none", "none"))
				f.call(t, 0, "GET", path+"/content", "", 403)
			case 21:
				mustAdmin(t, testfixture.FailAuditWrites(f.db))
				f.upload(t, 0, "rollback", []byte("x"), "", 500)
				f.call(t, 0, "PATCH", path, `{"name":"rollback","version":1}`, 500)
				f.call(t, 0, "DELETE", path, `{"version":1}`, 500)
				f.call(t, 0, "GET", path+"/content", "", 500)
				var row attachments.Record
				mustAdmin(t, f.db.Where("id = ?", a.ID).Take(&row).Error)
				if row.Version != 1 || row.DeletedAt != nil || row.Name != a.Name {
					t.Fatal("audit failure mutated metadata")
				}
				var count int64
				mustAdmin(t, f.db.Model(&attachments.Blob{}).Count(&count).Error)
				if count != 3 {
					t.Fatal("audit failure left/missing blobs")
				}
			case 22:
				mustAdmin(t, f.db.Model(&attachments.Blob{}).Where("attachment_id = ?", a.ID).Update("data", []byte("corrupt")).Error)
				w := f.call(t, 0, "GET", path+"/content", "", 500)
				if strings.Contains(w.Body.String(), "corrupt") {
					t.Fatal("corrupt body leaked")
				}
			case 23:
				r := httptest.NewRequest("DELETE", path, strings.NewReader(`{"version":1}`))
				r.AddCookie(&http.Cookie{Name: "x-token", Value: f.tokens[0]})
				r.Header.Set("Content-Type", "text/plain")
				w := httptest.NewRecorder()
				f.engine.ServeHTTP(w, r)
				if w.Code != 401 {
					t.Fatal("ambient Cookie mutation admitted")
				}
			case 24:
				mustAdmin(t, f.db.Exec("UPDATE starter_accounts SET enabled=FALSE WHERE id=?", strings.TrimPrefix(f.subjects[0], "gva:")).Error)
				f.call(t, 0, "GET", path, "", 401)
				mustAdmin(t, f.db.Exec("UPDATE starter_accounts SET enabled=TRUE,deleted_at=? WHERE id=?", time.Now(), strings.TrimPrefix(f.subjects[0], "gva:")).Error)
				f.call(t, 0, "GET", path, "", 401)
				mustAdmin(t, f.db.Exec("UPDATE starter_accounts SET deleted_at=NULL WHERE id=?", strings.TrimPrefix(f.subjects[0], "gva:")).Error)
				if e := testfixture.Account(context.Background(), f.db, f.subjects[0]); e == nil {
					t.Fatal("duplicate UUID accepted by current schema")
				}
				f.call(t, 0, "GET", path, "", 200)
			case 25:
				r := httptest.NewRequest("GET", path, nil)
				r.Header.Set("x-token", f.tokens[0])
				r.AddCookie(&http.Cookie{Name: "__Host-starter_oidc", Value: "forged"})
				w := httptest.NewRecorder()
				f.engine.ServeHTTP(w, r)
				if w.Code != 401 {
					t.Fatal("external cookie fallback")
				}
			case 26:
				for _, q := range []string{"?limit=0", "?limit=101", "?limit=x", "?offset=-1", "?offset=100001"} {
					f.call(t, 0, "GET", attachmentPath("alpha", "")+q, "", 400)
				}
				var rows []attachments.Record
				attachmentData(t, f.call(t, 0, "GET", attachmentPath("alpha", "")+"?limit=1&offset=1", "", 200), &rows)
				if len(rows) != 0 {
					t.Fatal("owner scope applied after pagination")
				}
			case 27:
				for _, body := range []string{`{"name":"x","version":1,"ownerId":"other"}`, `{"name":"x","version":1,"tenantId":"beta"}`, `{"name":"x","name":"y","version":1}`, `{"name":"x","version":1} {}`} {
					f.call(t, 0, "PATCH", path, body, 400)
				}
			case 28:
				suiteConfig.Starter.Attachments = false
				f.engine = Routers()
				f.call(t, 0, "GET", path, "", 404)
				w := f.call(t, 0, "GET", "/starter/capabilities", "", 200)
				if strings.Contains(strings.Split(w.Body.String(), `"spaces"`)[0], `"attachments"`) {
					t.Fatal("feature remains enabled")
				}
			case 29:
				f.call(t, 0, "POST", attachmentPath("alpha", ""), `{"file":"forged"}`, 400)
			case 30:
				w := f.call(t, 0, "GET", path, "", 200)
				if strings.Contains(w.Body.String(), "<script>") || strings.Contains(w.Body.String(), `"data":"`) {
					t.Fatal("metadata endpoint returned content")
				}
			case 31:
				r := httptest.NewRequest("GET", path+"/content", nil)
				r.Header.Set("x-token", f.tokens[0])
				r.Header.Set("Range", "bytes=0-2")
				w := httptest.NewRecorder()
				f.engine.ServeHTTP(w, r)
				if w.Code != 206 || w.Body.String() != "<sc" {
					t.Fatal("range incorrect")
				}
				mustAdmin(t, testfixture.SetCRUD(context.Background(), f.db, modules.Catalog(), "alpha", f.subjects[0], "none", "none"))
				r = httptest.NewRequest("GET", path+"/content", nil)
				r.Header.Set("x-token", f.tokens[0])
				r.Header.Set("If-Modified-Since", a.UpdatedAt.UTC().Format(http.TimeFormat))
				w = httptest.NewRecorder()
				f.engine.ServeHTTP(w, r)
				if w.Code != 403 {
					t.Fatal("conditional request bypassed revocation")
				}
			case 32:
				f.call(t, 0, "PATCH", path, `{"name":"current","version":1}`, 200)
				f.call(t, 0, "DELETE", path, `{"version":1}`, 409)
				f.call(t, 0, "GET", path+"/content", "", 200)
			}
		})
	}
}
