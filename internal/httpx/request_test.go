package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/clock"
)

func TestDecodeJSON(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name string `json:"name"`
			N    *int   `json:"n"`
		}
		if DecodeJSON(w, r, &in) {
			_, _ = io.WriteString(w, in.Name)
		}
	})
	for name, tt := range map[string]struct {
		contentType, body string
		status            int
		code              string
	}{
		"valid":              {"application/json", `{"name":"x","n":1}`, 200, ""},
		"charset":            {"application/json; charset=utf-8", ` {"name":"x"} `, 200, ""},
		"form":               {"application/x-www-form-urlencoded", `{"name":"x"}`, 415, CodeUnsupportedMediaType},
		"no type":            {"", `{"name":"x"}`, 415, CodeUnsupportedMediaType},
		"unknown member":     {"application/json", `{"name":"x","canary":1}`, 400, CodeInvalidJSON},
		"other case":         {"application/json", `{"Name":"x"}`, 400, CodeInvalidJSON},
		"repeated member":    {"application/json", `{"name":"x","name":"y"}`, 400, CodeInvalidJSON},
		"second value":       {"application/json", `{"name":"x"}{}`, 400, CodeInvalidJSON},
		"wrong type":         {"application/json", `{"name":1}`, 400, CodeInvalidJSON},
		"null":               {"application/json", `null`, 400, CodeInvalidJSON},
		"null member":        {"application/json", `{"name":"x","n":null}`, 400, CodeInvalidJSON},
		"array":              {"application/json", `[]`, 400, CodeInvalidJSON},
		"empty":              {"application/json", ``, 400, CodeInvalidJSON},
		"truncated":          {"application/json", `{"name":"canary`, 400, CodeInvalidJSON},
		"invalid UTF-8":      {"application/json", "{\"name\":\"\xff\"}", 400, CodeInvalidJSON},
		"larger than stated": {"application/json", `{"name":"` + strings.Repeat("x", 100) + `"}`, 413, CodeBodyTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
			r.ContentLength = -1
			if tt.contentType != "" {
				r.Header.Set("Content-Type", tt.contentType)
			}
			w := httptest.NewRecorder()
			LimitBody(64)(h).ServeHTTP(w, r)
			if tt.status == 200 {
				if w.Code != 200 || w.Body.String() != "x" {
					t.Errorf("response = %d %s", w.Code, w.Body)
				}
				return
			}
			wantProblem(t, w, tt.status, tt.code)
			if strings.Contains(w.Body.String(), "canary") {
				t.Errorf("the error quotes the input: %s", w.Body)
			}
		})
	}
}

func TestValidatorText(t *testing.T) {
	for s, want := range map[string]bool{
		"x": true, "Zo\u00eb &": true, "\u00e9\u00e9\u00e9\u00e9\u00e9": true, "xxxxx": true,
		"": false, "xxxxxx": false, " x": false, "x ": false, "a\nb": false, "a\x00b": false, "a\u0085b": false, "a\xffb": false,
	} {
		var v Validator
		v.Text(s, "f", 5)
		if got := len(v.errors) == 0; got != want {
			t.Errorf("%q: valid = %v, want %v", s, got, want)
		}
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2001:db8:ffff::/48")}
	for name, tt := range map[string]struct {
		peer      string
		forwarded []string
		want      string
	}{
		"direct":                       {"192.0.2.1:1234", nil, "192.0.2.1"},
		"untrusted peer sends header":  {"192.0.2.1:1234", []string{"203.0.113.9"}, "192.0.2.1"},
		"through a proxy":              {"10.0.0.1:1", []string{"203.0.113.9"}, "203.0.113.9"},
		"through two proxies":          {"10.0.0.1:1", []string{"203.0.113.9, 10.0.0.2"}, "203.0.113.9"},
		"forged entry before the real": {"10.0.0.1:1", []string{"198.51.100.7, 203.0.113.9"}, "203.0.113.9"},
		"forged trusted entry":         {"10.0.0.1:1", []string{"10.9.9.9, 203.0.113.9"}, "203.0.113.9"},
		"several headers":              {"10.0.0.1:1", []string{"198.51.100.7", "203.0.113.9"}, "203.0.113.9"},
		"proxy without header":         {"10.0.0.1:1", nil, "10.0.0.1"},
		"all trusted":                  {"10.0.0.1:1", []string{"10.0.0.3, 10.0.0.2"}, "10.0.0.3"},
		"garbage nearest":              {"10.0.0.1:1", []string{"203.0.113.9, unknown"}, "10.0.0.1"},
		"with port":                    {"10.0.0.1:1", []string{"203.0.113.9:5555"}, "203.0.113.9"},
		"IPv6":                         {"[2001:db8:ffff::1]:1", []string{"2001:db8::7"}, "2001:db8::7"},
		"IPv4-mapped peer and client":  {"[::ffff:10.0.0.1]:1", []string{"::ffff:203.0.113.9"}, "203.0.113.9"},
		"zone":                         {"[fe80::1%eth0]:1", nil, "fe80::1"},
		"no address":                   {"@", nil, "invalid IP"},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tt.peer
			r.Header["X-Forwarded-For"] = tt.forwarded
			var got string
			WithClientIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = ClientIP(r.Context()).String()
			})).ServeHTTP(httptest.NewRecorder(), r)
			if got != tt.want {
				t.Errorf("client IP = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestCursorRoundTrip(t *testing.T) {
	want := Position{Time: time.Date(2026, 1, 2, 3, 4, 5, 678901000, time.UTC), ID: uuid.NewV7()}
	list := NewList([]Position{want, {}}, 1, func(p Position) Position { return p })
	if len(list.Items) != 1 || list.NextCursor == "" {
		t.Fatalf("list = %+v", list)
	}
	var v Validator
	page := ParsePage(&v, url.Values{"cursor": {list.NextCursor}})
	if len(v.errors) != 0 || page.After == nil || *page.After != want || page.Limit != DefaultPageSize {
		t.Errorf("page = %+v, errors %v, want after %+v", page, v.errors, want)
	}
	if last := NewList[Position](nil, 1, nil); last.Items == nil || last.NextCursor != "" {
		t.Errorf("empty list = %+v", last)
	}
	for _, p := range []Position{{Time: time.UnixMicro(-1)}, {Time: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}} {
		if _, err := decodeCursor(encodeCursor(p)); err == nil {
			t.Errorf("cursor with time %v was accepted", p.Time)
		}
	}
}

func TestKeyCursor(t *testing.T) {
	list := NewKeyList([]string{"shop.example.com", "www.example.com"}, 1, func(s string) string { return s })
	if len(list.Items) != 1 || list.NextCursor != "c2hvcC5leGFtcGxlLmNvbQ" {
		t.Fatalf("list = %+v", list)
	}
	var v Validator
	if page := ParseKeyPage(&v, url.Values{"cursor": {list.NextCursor}, "limit": {"7"}}); len(v.errors) != 0 || page != (KeyPage{7, "shop.example.com"}) {
		t.Errorf("page = %+v, errors %v", page, v.errors)
	}
	for _, cursor := range []string{"", "*", "AA", "_w", list.NextCursor + "="} { // Nothing, no base64, U+0000, no UTF-8, padding.
		var v Validator
		if ParseKeyPage(&v, url.Values{"cursor": {cursor}}); len(v.errors) != 1 || v.errors[0].Field != "cursor" {
			t.Errorf("cursor %q: errors %v", cursor, v.errors)
		}
	}
	if list := NewKeyList[string](nil, 1, nil); list.Items == nil {
		t.Error("an empty list is null")
	}
}

func TestStandardStackLogsTheClientAddress(t *testing.T) {
	var logs strings.Builder
	h := Standard(text("ok"), Options{
		Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Clock: clock.NewFake(time.Unix(0, 0)), MaxBodyBytes: 16,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, // Contains httptest's peer.
	})
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if !slices.ContainsFunc(strings.Split(logs.String(), ","), func(s string) bool { return s == `"client_ip":"203.0.113.9"` || s == `"client_ip":"203.0.113.9"}`+"\n" }) {
		t.Errorf("log = %s", &logs)
	}
}

// A request that did not get its turn can be repeated, which the caller has to be able to tell from a fault of the server.
func TestServerErrorWhenBusy(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	for err, want := range map[error]struct {
		status           int
		code, retryAfter string
	}{
		fmt.Errorf("store: %w", ErrBusy): {http.StatusServiceUnavailable, CodeBusy, "10"},
		errors.New("canary"):             {http.StatusInternalServerError, CodeInternal, ""},
	} {
		w := httptest.NewRecorder()
		ServerError(w, httptest.NewRequest(http.MethodPost, "/", nil), logger, err)
		wantProblem(t, w, want.status, want.code)
		if got := w.Header().Get("Retry-After"); got != want.retryAfter {
			t.Errorf("%v: Retry-After = %q, want %q", err, got, want.retryAfter)
		}
	}
}

// A client that goes away is no fault of the server, but its going away hides none.
func TestServerErrorOfAnAbandonedRequest(t *testing.T) {
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	late, cancelLate := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancelLate()
	for name, tt := range map[string]struct {
		ctx   context.Context
		err   error
		level string
	}{
		"the client went away":              {gone, fmt.Errorf("store: %w", context.Canceled), "INFO"},
		"another error, the client is gone": {gone, errors.New("canary"), "ERROR"},
		"cancelled inside the server":       {t.Context(), context.Canceled, "ERROR"},
		"the time was up":                   {late, context.DeadlineExceeded, "ERROR"},
	} {
		var log strings.Builder
		w := httptest.NewRecorder()
		ServerError(w, httptest.NewRequestWithContext(tt.ctx, http.MethodPost, "/", nil), slog.New(slog.NewJSONHandler(&log, nil)), tt.err)
		wantProblem(t, w, http.StatusInternalServerError, CodeInternal)
		if !strings.Contains(log.String(), `"level":"`+tt.level+`"`) {
			t.Errorf("%s: log = %s", name, log.String())
		}
	}
}
