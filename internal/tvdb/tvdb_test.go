package tvdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient(t *testing.T) {
	logins := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			if body["apikey"] != "k" {
				w.WriteHeader(401)
				return
			}
			logins++
			w.Write([]byte(`{"data":{"token":"tok"}}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.URL.Path == "/series/78874/extended":
			w.Write([]byte(`{"data":{"seasons":[{"type":{"type":"official"}},{"type":{"type":"dvd"}},{"type":{"type":"official"}}]}}`))
		case r.URL.Path == "/series/78874/episodes/dvd/eng" && r.URL.Query().Get("page") == "0":
			w.Write([]byte(`{"data":{"episodes":[{"id":1,"seasonNumber":1,"number":1,"name":"Serenity","image":"/banners/1.jpg","aired":"2002-12-20","runtime":86}]},"links":{"next":"x"}}`))
		case r.URL.Path == "/series/78874/episodes/dvd/eng" && r.URL.Query().Get("page") == "1":
			w.Write([]byte(`{"data":{"episodes":[{"id":2,"seasonNumber":1,"number":2,"name":"The Train Job"}]},"links":{"next":null}}`))
		case r.URL.Path == "/series/78874/episodes/absolute/eng":
			w.WriteHeader(404)
		case r.URL.Path == "/series/78874/episodes/absolute":
			w.Write([]byte(`{"data":{"episodes":[{"id":3,"seasonNumber":1,"number":14,"name":"Objects in Space"}]},"links":{}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: "k"}
	types, err := c.SeasonTypes(context.Background(), 78874)
	if err != nil || strings.Join(types, ",") != "official,dvd" {
		t.Fatalf("types %v %v", types, err)
	}
	eps, err := c.Episodes(context.Background(), 78874, "dvd")
	if err != nil || len(eps) != 2 || eps[0].Image != "https://artworks.thetvdb.com/banners/1.jpg" || eps[1].Name != "The Train Job" {
		t.Fatalf("dvd %+v %v", eps, err)
	}
	if eps, err := c.Episodes(context.Background(), 78874, "absolute"); err != nil || len(eps) != 1 || eps[0].Number != 14 {
		t.Errorf("absolute without English %+v %v", eps, err)
	}
	if logins != 1 {
		t.Errorf("logins %d", logins)
	}
	if _, err := (&Client{BaseURL: srv.URL, Key: "bad"}).SeasonTypes(context.Background(), 1); err == nil || !strings.Contains(err.Error(), "rejected the key") {
		t.Errorf("bad key: %v", err)
	}
	if _, err := (&Client{BaseURL: srv.URL}).SeasonTypes(context.Background(), 1); err == nil {
		t.Error("no key")
	}
}
