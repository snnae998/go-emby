package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TMDB poster enrichment: items whose NFO carries a TMDB id (or that can be
// found by title search) get a remote poster URL stored in items.poster.
// serveImage already proxies image.tmdb.org URLs, so no local files needed.
// Requires TMDB_API_KEY (v3 key) or TMDB_ACCESS_TOKEN (v4 bearer token).

var tmdbHTTP = &http.Client{Timeout: 20 * time.Second}

func tmdbBase() string {
	if b := strings.TrimSpace(os.Getenv("TMDB_API_BASE")); b != "" {
		return strings.TrimSuffix(b, "/")
	}
	return "https://api.themoviedb.org/3"
}

func tmdbConfigured() bool {
	return strings.TrimSpace(os.Getenv("TMDB_API_KEY")) != "" ||
		strings.TrimSpace(os.Getenv("TMDB_ACCESS_TOKEN")) != ""
}

func tmdbGet(path string, query url.Values, out any) error {
	if query == nil {
		query = url.Values{}
	}
	query.Set("language", "zh-CN")
	token := strings.TrimSpace(os.Getenv("TMDB_ACCESS_TOKEN"))
	key := strings.TrimSpace(os.Getenv("TMDB_API_KEY"))
	if token == "" && key != "" {
		query.Set("api_key", key)
	}
	u := tmdbBase() + path + "?" + query.Encode()
	req, e := http.NewRequest("GET", u, nil)
	if e != nil {
		return e
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/json")
	res, e := tmdbHTTP.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return fmt.Errorf("tmdb status %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}

func tmdbPosterPath(kind, tmdbID string, season int) (string, error) {
	var path string
	switch kind {
	case "Movie":
		path = "/movie/" + tmdbID
	case "Series":
		path = "/tv/" + tmdbID
	case "Season":
		path = "/tv/" + tmdbID + "/season/" + strconv.Itoa(season)
	default:
		return "", fmt.Errorf("kind %s unsupported", kind)
	}
	var v struct {
		PosterPath string `json:"poster_path"`
	}
	if e := tmdbGet(path, nil, &v); e != nil {
		return "", e
	}
	return v.PosterPath, nil
}

var junkTokens = map[string]bool{
	"4k": true, "8k": true, "2160p": true, "1080p": true, "720p": true, "480p": true,
	"web-dl": true, "webrip": true, "bluray": true, "h265": true, "h264": true,
	"x265": true, "x264": true, "web": true, "dl": true,
	"hevc": true, "hdr": true, "sdr": true, "ddp": true, "dts": true, "aac": true,
	"高码": true, "帧率": true, "国语": true, "中字": true, "字幕": true, "完结": true,
}

// cleanSearchTitle strips release-group junk from a folder-derived title,
// e.g. "旁观者 (2025) 4K 高码 SDR 60帧率" -> "旁观者".
func cleanSearchTitle(title string) string {
	for _, open := range []string{"(", "（", "[", "【"} {
		if i := strings.Index(title, open); i > 0 {
			title = title[:i]
		}
	}
	fields := strings.FieldsFunc(title, func(r rune) bool {
		return r == ' ' || r == '.' || r == '_'
	})
	kept := fields[:0]
	for _, f := range fields {
		if junkTokens[strings.ToLower(f)] {
			continue
		}
		if len(f) == 4 && f[0] == '2' && f[1] == '0' {
			continue // year token
		}
		kept = append(kept, f)
	}
	if len(kept) == 0 {
		return strings.TrimSpace(title)
	}
	return strings.Join(kept, " ")
}

func tmdbSearchID(kind, title string, year int) (string, error) {
	media := "movie"
	if kind == "Series" || kind == "Season" {
		media = "tv"
	}
	clean := cleanSearchTitle(title)
	attempts := []url.Values{{"query": {clean}}}
	if year > 0 {
		q := url.Values{"query": {clean}}
		if media == "movie" {
			q.Set("year", strconv.Itoa(year))
		} else {
			q.Set("first_air_date_year", strconv.Itoa(year))
		}
		attempts = []url.Values{q, {"query": {clean}}}
	}
	for _, q := range attempts {
		var v struct {
			Results []struct {
				ID         int    `json:"id"`
				PosterPath string `json:"poster_path"`
			} `json:"results"`
		}
		if e := tmdbGet("/search/"+media, q, &v); e != nil {
			return "", e
		}
		for _, r := range v.Results {
			if r.PosterPath != "" {
				return strconv.Itoa(r.ID), nil
			}
		}
		if len(v.Results) > 0 {
			return strconv.Itoa(v.Results[0].ID), nil
		}
	}
	log.Printf("tmdb posters: search %q (clean %q) found nothing", title, clean)
	return "", nil
}

func tmdbIDFor(x Item, n sidecar) string {
	if id := strings.TrimSpace(n.TMDB); id != "" {
		return id
	}
	for _, u := range n.UniqueIDs {
		if strings.EqualFold(u.Type, "tmdb") && strings.TrimSpace(u.Value) != "" {
			return strings.TrimSpace(u.Value)
		}
	}
	return ""
}

// enrichTMDBPosters fills items.poster with a TMDB image URL for every
// Movie/Series/Season in lib (or all libraries when lib is "") that has no
// poster yet. Runs in the background; safe to call repeatedly.
func (a *App) enrichTMDBPosters(lib string) {
	if !tmdbConfigured() {
		return
	}
	query := "SELECT " + cols + " FROM items WHERE poster='' AND kind IN ('Movie','Series','Season')"
	var args []any
	if lib != "" {
		query += " AND lib=?"
		args = append(args, lib)
	}
	rows, e := a.db.Query(query, args...)
	if e != nil {
		log.Printf("tmdb posters: query failed: %v", e)
		return
	}
	var items []Item
	for rows.Next() {
		if x, e := readItem(rows); e == nil {
			items = append(items, x)
		}
	}
	rows.Close()
	if len(items) == 0 {
		return
	}
	log.Printf("tmdb posters: enriching %d items", len(items))
	var wg sync.WaitGroup
	var mu sync.Mutex
	done, failed := 0, 0
	sem := make(chan struct{}, 4)
	for _, x := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func(x Item) {
			defer wg.Done()
			defer func() { <-sem }()
			ok := a.enrichOnePoster(x)
			mu.Lock()
			if ok {
				done++
			} else {
				failed++
			}
			mu.Unlock()
		}(x)
	}
	wg.Wait()
	log.Printf("tmdb posters: done %d, failed %d", done, failed)
}

func (a *App) enrichOnePoster(x Item) bool {
	n := a.metadata(x)
	id := tmdbIDFor(x, n)
	if id == "" {
		var e error
		id, e = tmdbSearchID(x.Kind, x.Name, x.Year)
		if e != nil {
			log.Printf("tmdb posters: search %q failed: %v", x.Name, e)
			return false
		}
		if id == "" {
			return false
		}
	}
	p, e := tmdbPosterPath(x.Kind, id, x.Season)
	if e != nil {
		log.Printf("tmdb posters: %s %s failed: %v", x.Kind, id, e)
		return false
	}
	if p == "" {
		return false
	}
	poster := "https://image.tmdb.org/t/p/w500" + p
	if _, e := a.db.Exec("UPDATE items SET poster=? WHERE id=? AND poster=''", poster, x.ID); e != nil {
		return false
	}
	return true
}

func (a *App) tmdbPostersAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		fail(w, 405, "POST required")
		return
	}
	if !tmdbConfigured() {
		fail(w, 400, "未配置 TMDB_API_KEY 或 TMDB_ACCESS_TOKEN")
		return
	}
	var b struct{ Lib string }
	_ = body(w, r, &b)
	go a.enrichTMDBPosters(b.Lib)
	respond(w, M{"ok": true, "Message": "TMDB 海报补全已启动，请在日志中查看进度"})
}
