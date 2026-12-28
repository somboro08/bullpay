package app

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/bullpay/api/internal/platform/config"
)

type mailbox struct{ to, last []string }

func (m *mailbox) Send(_ context.Context, to, subject, _ string) error {
	m.to, m.last = append(m.to, to), append(m.last, regexp.MustCompile(`\d{6}`).FindString(subject))
	return nil
}

func TestStagingIsHardenedButAllowsTheSimulator(t *testing.T) {
	env := map[string]string{"APP_ENV": "staging", "APP_SECRET": strings.Repeat("s", 32),
		"DATABASE_URL": "postgres://x", "EMAIL_FROM": "a@example.com", "MAILERSEND_API_KEY": "k"}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Production() || !cfg.SandboxPayments() || !cfg.EmailLogin {
		t.Fatalf("unexpected staging config: %+v", cfg)
	}
	env["APP_ENV"] = "production"
	if _, err := config.Load(func(k string) string { return env[k] }); err == nil {
		t.Fatal("production must not rely on unverified phone numbers by default")
	}
}

func TestEmailSignIn(t *testing.T) {
	w := newWorld(t)
	box := &mailbox{}
	w.a.Identity.Mail, w.a.Identity.ExposeOTP = box, false
	request := func(email string) (int, obj) {
		w.clock.Add(31e9)
		return w.call("POST", "/v1/auth/otp/request", "", obj{"phone": "+22997000001", "email": email})
	}
	status, out := request("Awa@example.com")
	if status != http.StatusOK || out["dev_code"] != nil || len(box.last) != 1 || box.to[0] != "awa@example.com" {
		t.Fatalf("request: %d %v %v", status, out, box)
	}
	status, out = w.call("POST", "/v1/auth/otp/verify", "", obj{"phone": "+22997000001", "code": box.last[0]})
	if status != http.StatusOK {
		t.Fatalf("verify: %d %v", status, out)
	}
	// Someone else's address never receives a code for this account, and the
	// answer does not reveal it.
	if status, _ = request("thief@example.com"); status != http.StatusOK || len(box.to) != 1 {
		t.Fatalf("a code was sent to a stranger: %d %v", status, box.to)
	}
	if status, _ = request("awa@example.com"); status != http.StatusOK || len(box.to) != 2 {
		t.Fatalf("the owner gets a new code: %d %v", status, box.to)
	}
}

func TestProductPhotoAndPublicPage(t *testing.T) {
	w := newWorld(t)
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n0000"))
	if status, _ := w.call("POST", "/v1/media", "", obj{"data_base64": png}); status == http.StatusCreated {
		t.Fatal("anonymous upload accepted")
	}
	html := base64.StdEncoding.EncodeToString([]byte("<html><script></script>"))
	if status, _ := w.call("POST", "/v1/media", "key", obj{"data_base64": html}); status != http.StatusBadRequest {
		t.Fatalf("non image accepted: %d", status)
	}
	status, out := w.call("POST", "/v1/media", "key", obj{"data_base64": png})
	if status != http.StatusCreated {
		t.Fatalf("upload: %d %v", status, out)
	}
	image := out["url"].(string)
	res := httptest.NewRecorder()
	w.h.ServeHTTP(res, httptest.NewRequest("GET", image[strings.Index(image, "/v1/media/"):], nil))
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("download: %d %s", res.Code, res.Header().Get("Content-Type"))
	}

	_, cat := w.call("POST", "/v1/catalogs", "key", obj{"name": "Pagnes"})
	id := cat["id"].(string)
	status, product := w.call("POST", "/v1/catalogs/"+id+"/products", "key",
		obj{"title": "Pagne", "price_minor": 5000, "currency": "XOF", "stock": 3, "images": []string{image}})
	if status != http.StatusOK || !strings.HasSuffix(product["url"].(string), "/produit/"+product["id"].(string)) {
		t.Fatalf("product: %d %v", status, product)
	}
	path := "/v1/public/products/" + product["id"].(string)
	if status, _ = w.call("GET", path, "", nil); status != http.StatusNotFound {
		t.Fatalf("a draft must stay hidden: %d", status)
	}
	w.call("PUT", "/v1/catalogs/"+id, "key", obj{"status": "published"})
	status, page := w.call("GET", path, "", nil)
	if status != http.StatusOK || page["merchant_name"] != "Boutique" {
		t.Fatalf("public page: %d %v", status, page)
	}
}
