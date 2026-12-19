package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/agore-dev/agore/internal/version"
)

func exactConstraint(t *testing.T, raw string) version.Constraint {
	t.Helper()
	c, err := version.ParseConstraint(raw)
	if err != nil {
		t.Fatalf("ParseConstraint(%q): %v", raw, err)
	}
	return c
}

func TestResolveReleaseExactPrefersVTag(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var listCalls int
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/agore-foo/releases/tags/v0.4.2", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(Release{TagName: "v0.4.2"})
	})
	mux.HandleFunc("/repos/acme/agore-foo/releases", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		listCalls++
		mu.Unlock()
		_ = json.NewEncoder(w).Encode([]Release{{TagName: "v0.9.0"}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := NewGitHubClient(srv.URL, "")

	rel, err := client.ResolveRelease(context.Background(), "acme", "agore-foo", exactConstraint(t, "0.4.2"))
	if err != nil {
		t.Fatalf("ResolveRelease exact: %v", err)
	}
	if rel.Version.String() != "0.4.2" || rel.TagName != "v0.4.2" {
		t.Errorf("release = version %s tag %q", rel.Version, rel.TagName)
	}
	mu.Lock()
	defer mu.Unlock()
	if listCalls != 0 {
		t.Errorf("list endpoint called %d times, want direct tag lookup only", listCalls)
	}
	if len(paths) != 1 || paths[0] != "/repos/acme/agore-foo/releases/tags/v0.4.2" {
		t.Errorf("requested paths = %v", paths)
	}
}

func TestResolveReleaseExactFallsBackToBareTagOn404(t *testing.T) {
	var listCalls int
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/agore-foo/releases/tags/v0.4.2", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	})
	mux.HandleFunc("/repos/acme/agore-foo/releases/tags/0.4.2", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Release{TagName: "0.4.2"})
	})
	mux.HandleFunc("/repos/acme/agore-foo/releases", func(w http.ResponseWriter, _ *http.Request) {
		listCalls++
		_ = json.NewEncoder(w).Encode([]Release{{TagName: "v0.9.0"}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := NewGitHubClient(srv.URL, "")

	rel, err := client.ResolveRelease(context.Background(), "acme", "agore-foo", exactConstraint(t, "0.4.2"))
	if err != nil {
		t.Fatalf("ResolveRelease bare tag fallback: %v", err)
	}
	if rel.Version.String() != "0.4.2" || rel.TagName != "0.4.2" {
		t.Errorf("release = version %s tag %q", rel.Version, rel.TagName)
	}
	if listCalls != 0 {
		t.Errorf("list endpoint called %d times, want tag fallback only", listCalls)
	}
}

func TestResolveReleaseExactRejectsDraftAndMismatchThenLists(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/agore-foo/releases/tags/v0.4.2", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Release{TagName: "v0.4.2", Draft: true})
	})
	mux.HandleFunc("/repos/acme/agore-foo/releases/tags/0.4.2", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Release{TagName: "0.4.3"})
	})
	mux.HandleFunc("/repos/acme/agore-foo/releases", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]Release{{TagName: "v0.4.2"}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := NewGitHubClient(srv.URL, "")

	rel, err := client.ResolveRelease(context.Background(), "acme", "agore-foo", exactConstraint(t, "0.4.2"))
	if err != nil {
		t.Fatalf("ResolveRelease list fallback: %v", err)
	}
	if rel.Version.String() != "0.4.2" || rel.Draft {
		t.Errorf("release = version %s draft %v", rel.Version, rel.Draft)
	}
}

func TestResolveReleaseFollowsLinkPaginationUpToFivePages(t *testing.T) {
	var mu sync.Mutex
	var requested []int
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/agore-pages/releases", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("per_page"); got != "100" {
			t.Errorf("per_page = %q, want 100", got)
		}
		page := 1
		if raw := r.URL.Query().Get("page"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				t.Errorf("invalid page %q: %v", raw, err)
				http.Error(w, "bad page", http.StatusBadRequest)
				return
			}
			page = n
		}
		mu.Lock()
		requested = append(requested, page)
		mu.Unlock()
		if page > 6 {
			http.Error(w, "unexpected page", http.StatusNotFound)
			return
		}
		if page < 6 {
			next := fmt.Sprintf("/repos/acme/agore-pages/releases?page=%d", page+1)
			w.Header().Set("Link", fmt.Sprintf("<%s>; rel=\"next\"", next))
		}
		_ = json.NewEncoder(w).Encode([]Release{{TagName: fmt.Sprintf("v0.%d.0", page)}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := NewGitHubClient(srv.URL, "")

	rel, err := client.ResolveRelease(context.Background(), "acme", "agore-pages", exactConstraint(t, "0"))
	if err != nil {
		t.Fatalf("ResolveRelease paginated: %v", err)
	}
	if rel.Version.String() != "0.5.0" {
		t.Errorf("version = %s, want 0.5.0 from the fifth page", rel.Version)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requested) != 5 {
		t.Errorf("requested pages = %v, want exactly 5", requested)
	}
	for i, page := range requested {
		if page != i+1 {
			t.Errorf("requested page %d = %d", i, page)
		}
	}
}
