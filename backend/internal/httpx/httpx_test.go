package httpx

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	cases := map[string]struct {
		in     string
		status int // 0 = success
	}{
		"ok":            {`{"name":"a"}`, 0},
		"empty":         {``, 400},
		"malformed":     {`{"name":`, 400},
		"wrong type":    {`{"name":1}`, 400},
		"unknown field": {`{"name":"a","x":1}`, 400},
		"two objects":   {`{"name":"a"}{"name":"b"}`, 400},
		"too large":     {`{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`, 413},
	}
	for name, tc := range cases {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.in))
		var dst body
		err := ReadJSON(httptest.NewRecorder(), r, &dst)
		var apiErr *Error
		switch {
		case tc.status == 0 && err != nil:
			t.Errorf("%s: unexpected error %v", name, err)
		case tc.status != 0 && (!errors.As(err, &apiErr) || apiErr.Status != tc.status):
			t.Errorf("%s: got %v, want status %d", name, err, tc.status)
		}
	}
}

func TestHandleHidesInternalErrors(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := Handle(log, func(w http.ResponseWriter, r *http.Request) error {
		return errors.New("pq: password authentication failed for user secret")
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}

	h = Handle(log, func(w http.ResponseWriter, r *http.Request) error {
		return Validation{"title": "required"}.Err()
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), `"title":"required"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}
