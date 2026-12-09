package update

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
)

func TestTagFromRedirectLocation(t *testing.T) {
	ok := []struct{ loc, want string }{
		{"/csuftt/uniterm/releases/tag/v2.1.0.4", "v2.1.0.4"},
		{"https://github.com/csuftt/uniterm/releases/tag/v2.1.0.4", "v2.1.0.4"},
		{"/csuftt/uniterm/releases/tag/1.2.3", "1.2.3"},
		{"/csuftt/uniterm/releases/tag/v1.0.0-rc.1", "v1.0.0-rc.1"},
	}
	for _, c := range ok {
		got, err := tagFromRedirectLocation(c.loc)
		if err != nil || got != c.want {
			t.Errorf("tagFromRedirectLocation(%q) = %q, %v; want %q", c.loc, got, err, c.want)
		}
	}
	bad := []string{
		"/csuftt/uniterm/releases/latest",
		"",
		"https://evil.example/somewhere",
		"/csuftt/uniterm/releases/tag/v1.0.0/extra",
		"/csuftt/uniterm/releases/tag/",
		"/csuftt/uniterm/releases/tag/../secret",
	}
	for _, loc := range bad {
		if got, err := tagFromRedirectLocation(loc); err == nil {
			t.Errorf("tagFromRedirectLocation(%q) = %q, want error", loc, got)
		}
	}
}

func TestRedirectReleaseFromTag(t *testing.T) {
	rel := redirectReleaseFromTag("v2.1.0.4")
	if rel.TagName != "v2.1.0.4" {
		t.Fatalf("TagName = %q", rel.TagName)
	}
	wantZip := "https://github.com/csuftt/uniterm/releases/download/v2.1.0.4/uniterm-" +
		runtime.GOOS + "-" + runtime.GOARCH + "-portable-v2.1.0.4.zip"
	if len(rel.Assets) != 2 {
		t.Fatalf("assets = %d, want 2", len(rel.Assets))
	}
	if rel.Assets[0].Name != "uniterm-"+runtime.GOOS+"-"+runtime.GOARCH+"-portable-v2.1.0.4.zip" ||
		rel.Assets[0].BrowserDownloadURL != wantZip {
		t.Errorf("portable asset = %+v, want url %q", rel.Assets[0], wantZip)
	}
	if rel.Assets[1].Name != "checksums.txt" {
		t.Errorf("second asset = %+v, want checksums.txt", rel.Assets[1])
	}
	// The synthesized URLs must pass the official-download validation, or the
	// candidates and checksums fetch would reject them later.
	for _, a := range rel.Assets {
		if err := allowedDownloadURL(a.BrowserDownloadURL); err != nil {
			t.Errorf("allowedDownloadURL(%q) = %v, want nil", a.BrowserDownloadURL, err)
		}
	}
}

func TestReleaseViaRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://github.com/csuftt/uniterm/releases/tag/v9.9.9", http.StatusFound)
	}))
	defer srv.Close()
	rel, err := releaseViaRedirect(srv.URL)
	if err != nil {
		t.Fatalf("releaseViaRedirect: %v", err)
	}
	if rel.TagName != "v9.9.9" {
		t.Fatalf("TagName = %q, want v9.9.9", rel.TagName)
	}

	// A page served without a redirect is unusable for the probe.
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not a redirect"))
	}))
	defer ok.Close()
	if _, err := releaseViaRedirect(ok.URL); err == nil {
		t.Fatal("releaseViaRedirect on a 200 page should fail")
	}

	// A redirect to a non-tag location must be rejected.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://github.com/csuftt/uniterm/releases/latest", http.StatusFound)
	}))
	defer bad.Close()
	if _, err := releaseViaRedirect(bad.URL); err == nil {
		t.Fatal("releaseViaRedirect to /releases/latest should fail")
	}
}
