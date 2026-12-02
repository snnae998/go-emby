package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTMDBPosterPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "api_key=testkey") {
			t.Errorf("missing api_key in %s", r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/movie/123":
			w.Write([]byte(`{"poster_path":"/abc.jpg"}`))
		case "/tv/456/season/2":
			w.Write([]byte(`{"poster_path":"/s2.jpg"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("TMDB_API_BASE", srv.URL)
	t.Setenv("TMDB_API_KEY", "testkey")
	t.Setenv("TMDB_ACCESS_TOKEN", "")

	p, e := tmdbPosterPath("Movie", "123", 0)
	if e != nil || p != "/abc.jpg" {
		t.Fatalf("movie poster = %q, %v", p, e)
	}
	p, e = tmdbPosterPath("Season", "456", 2)
	if e != nil || p != "/s2.jpg" {
		t.Fatalf("season poster = %q, %v", p, e)
	}
	if _, e = tmdbPosterPath("Episode", "1", 0); e == nil {
		t.Fatal("episode should be unsupported")
	}
}

func TestTMDBSearchID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/movie" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"results":[{"id":7,"poster_path":""},{"id":8,"poster_path":"/x.jpg"}]}`))
	}))
	defer srv.Close()
	t.Setenv("TMDB_API_BASE", srv.URL)
	t.Setenv("TMDB_API_KEY", "testkey")
	t.Setenv("TMDB_ACCESS_TOKEN", "")

	id, e := tmdbSearchID("Movie", "旁观者", 2025)
	if e != nil || id != "8" {
		t.Fatalf("search id = %q, %v; want 8 (first with poster)", id, e)
	}
}

func TestCleanSearchTitle(t *testing.T) {
	cases := map[string]string{
		"旁观者 (2025) 4K 高码 SDR 60帧率":   "旁观者",
		"碟中谍8：最终清算 (2025)":           "碟中谍8：最终清算",
		"Movie.Name.2024.1080p.WEB-DL": "Movie Name",
		"罗小黑战记 2":                     "罗小黑战记 2",
	}
	for in, want := range cases {
		if got := cleanSearchTitle(in); got != want {
			t.Errorf("cleanSearchTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTMDBIDFor(t *testing.T) {
	if got := tmdbIDFor(Item{}, sidecar{TMDB: " 42 "}); got != "42" {
		t.Fatalf("tmdb field = %q", got)
	}
	n := sidecar{}
	n.UniqueIDs = append(n.UniqueIDs, struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	}{Type: "Tmdb", Value: "99"})
	if got := tmdbIDFor(Item{}, n); got != "99" {
		t.Fatalf("uniqueid = %q", got)
	}
}
