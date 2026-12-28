package subscription

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchRedactionAndHWID(t *testing.T) {
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-HWID") != "" {
			t.Error("device ID forwarded to another origin")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer dst.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-HWID") != "device" {
			t.Error("missing device ID")
		}
		http.Redirect(w, r, dst.URL, http.StatusFound)
	}))
	defer src.Close()
	url := src.URL + "/secret-token"
	if _, err := Fetch(t.Context(), url, "device"); err != nil {
		t.Fatal(err)
	}
	if _, err := FetchProfiles(t.Context(), url, "device"); err == nil {
		t.Fatal("accepted HTTP profile URL")
	}
	src.Close()
	if _, err := Fetch(t.Context(), url, "device"); err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("fetch failed to redact the subscription URL: %v", err)
	}
}
