package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/time/rate"

	"go-microservice/handlers"
	"go-microservice/metrics"
	"go-microservice/services"
)

func TestUsersAPI(t *testing.T) {
	var events []string
	router := testRouter(rate.NewLimiter(rate.Inf, 1), func(action string, id int) {
		events = append(events, action+" "+strconv.Itoa(id))
	})
	const users = "/api/users"
	const user = users + "/1"

	testCases := []struct {
		method string
		path   string
		body   string
		status int
		want   string
	}{
		{http.MethodGet, users, "", http.StatusOK, "[]"},
		{http.MethodPost, users, `{"name":"X","email":"invalid"}`, http.StatusBadRequest, "email"},
		{http.MethodPost, users, `{"name":"X",`, http.StatusBadRequest, "JSON"},
		{http.MethodPost, users, `{"name":"X","email":"x@example.test"} {}`, http.StatusBadRequest, "JSON"},
		{http.MethodPost, users, strings.Repeat(" ", 8193), http.StatusRequestEntityTooLarge, "8 KiB"},
		{http.MethodPost, users, `{"id":99,"name":" Ada ","email":"ada@example.test"}`, http.StatusCreated, `"id":1,"name":"Ada"`},
		{http.MethodGet, user, "", http.StatusOK, `"email":"ada@example.test"`},
		{http.MethodGet, users, "", http.StatusOK, `[{"id":1`},
		{http.MethodPut, user, `{"name":"Grace","email":"grace@example.test"}`, http.StatusOK, `"id":1,"name":"Grace"`},
		{http.MethodPatch, user, "", http.StatusMethodNotAllowed, "method not allowed"},
		{http.MethodGet, users + "/zero", "", http.StatusBadRequest, "positive integer"},
		{http.MethodDelete, user, "", http.StatusNoContent, ""},
		{http.MethodGet, user, "", http.StatusNotFound, "user not found"},
	}
	for _, test := range testCases {
		res := request(router, test.method, test.path, test.body)
		if res.Code != test.status || !strings.Contains(res.Body.String(), test.want) {
			t.Fatalf("%s %s: got %d %q, want %d containing %q", test.method, test.path, res.Code, res.Body, test.status, test.want)
		}
		if test.status == http.StatusCreated && res.Header().Get("Location") != user {
			t.Fatalf("unexpected Location %q", res.Header().Get("Location"))
		}
		if test.status == http.StatusNoContent && res.Body.Len() != 0 {
			t.Fatalf("DELETE response has a body: %q", res.Body)
		}
	}
	if want := []string{"CREATE 1", "UPDATE 1", "DELETE 1"}; !slices.Equal(events, want) {
		t.Fatalf("got events %v, want %v", events, want)
	}
}

func TestRateLimitedResponsesAreMeasured(t *testing.T) {
	router := testRouter(rate.NewLimiter(0, 1), func(string, int) {})
	request(router, http.MethodGet, "/api/users/784", "")
	res := request(router, http.MethodGet, "/api/users/785", "")
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") != "1" {
		t.Fatalf("expected 429 and Retry-After, got %d %v", res.Code, res.Header())
	}
	scrape := request(router, http.MethodGet, "/metrics", "").Body.String()
	for _, want := range []string{
		`http_requests_total{endpoint="/api/users/{id}",method="GET",status="404"} 1`,
		`http_request_errors_total{endpoint="/api/users/{id}",method="GET",status="429"} 1`,
		`http_request_duration_seconds_count{endpoint="/api/users/{id}",method="GET",status="429"} 1`,
	} {
		if !strings.Contains(scrape, want) {
			t.Errorf("metrics missing %q", want)
		}
	}
}

func testRouter(limiter *rate.Limiter, publish func(string, int)) http.Handler {
	users := handlers.NewUserHandler(services.NewUserService(), publish, func(string, error) {})
	return newRouter(users, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}, metrics.New(), limiter)
}

func request(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(method, path, strings.NewReader(body)))
	return res
}
