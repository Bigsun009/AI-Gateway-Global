package adapter

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestModelsContract(t *testing.T) {
	for _, x := range []struct {
		name, typ, body string
		status          int
		good            bool
	}{
		{"valid", "application/json", `{"data":[{"id":"model-a"},{"id":"модель-б"}]}`, 200, true},
		{"empty", "application/json", `{"data":[]}`, 200, true},
		{"duplicate", "application/json", `{"data":[{"id":"a"},{"id":"a"}]}`, 200, false},
		{"empty id", "application/json", `{"data":[{"id":""}]}`, 200, false},
		{"wrong schema", "application/json", `{"models":[]}`, 200, false},
		{"wrong MIME", "text/html", `{"data":[]}`, 200, false},
		{"auth", "application/json", `{"data":[]}`, 401, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer test" {
					t.Error("unexpected request")
				}
				w.Header().Set("Content-Type", x.typ)
				w.WriteHeader(x.status)
				fmt.Fprint(w, x.body)
			}))
			defer s.Close()
			_, e := New(s.URL+"/v1", "test").Models(context.Background())
			if (e == nil) != x.good {
				t.Fatalf("unexpected result %v", e)
			}
		})
	}
}

func TestPathHealthHysteresis(t *testing.T) {
	c := New("http://127.0.0.1:1/v1", "x")
	if c.Health().State != "UNKNOWN" {
		t.Fatal(c.Health())
	}
	for i := 0; i < 3; i++ {
		c.health.observe(0, nil, context.DeadlineExceeded)
	}
	if c.Health().State != "DEGRADED" {
		t.Fatal(c.Health())
	}
	c.health.observe(0, &http.Response{StatusCode: 401}, nil)
	if c.Health().State != "WATCH" {
		t.Fatal(c.Health())
	}
	for i := 0; i < 2; i++ {
		c.health.observe(0, &http.Response{StatusCode: 200}, nil)
	}
	if c.Health().State != "HEALTHY" || c.Health().Failures != 3 {
		t.Fatal(c.Health())
	}
}
