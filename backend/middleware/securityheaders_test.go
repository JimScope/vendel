package middleware

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"
)

// PocketBase's OAuth2 success page closes its window with an inline script, which the policy must allow by its hash.
func TestCSPAllowsOAuth2SuccessPageScript(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	client := subscriptions.NewDefaultClient()
	client.Subscribe("@oauth2")
	go func() { <-client.Channel() }()
	app.SubscriptionsBroker().Register(client)

	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	router.BindFunc(SecurityHeadersMiddleware)
	mux, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/oauth2-redirect?code=x&state="+client.Id(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	scripts := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(rec.Body.String(), -1)
	if len(scripts) == 0 {
		t.Fatal("the success page has no inline script any more: remove oauth2CloseScriptHash")
	}
	for _, s := range scripts {
		sum := sha256.Sum256([]byte(s[1]))
		hash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(rec.Header().Get("Content-Security-Policy"), hash) {
			t.Errorf("the policy blocks %q: it needs %s", s[1], hash)
		}
	}
}
