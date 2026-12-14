package control

import (
	"context"
	"easyspyserv/internal/server"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRetune(t *testing.T) {
	s := station{ctx: context.Background(), source: server.Config{Device: "tone", Rate: 1000000}, status: Status{Retunable: true, High: 4000000000}}
	s.open(14100000, false)
	defer s.close()
	h := s.handler("secret")
	for _, code := range []int{401, 200, 409} {
		req := httptest.NewRequest("POST", "/v1/retune", strings.NewReader(`{"frequency_hz":7100000,"expected_generation":1}`))
		if code != 401 {
			req.Header.Set("Authorization", "Bearer secret")
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != code {
			t.Fatal(rr.Code, rr.Body.String())
		}
	}
	if s.status.Generation != 2 || s.status.Center != 7100000 || s.current.Blocks() == 0 {
		t.Fatal(s.status)
	}
}
func TestConcurrentChange(t *testing.T) {
	s := station{ctx: context.Background(), source: server.Config{Device: "tone", Rate: 96000}, status: Status{Retunable: true, Low: 1000, High: 4000000000}}
	s.open(14100000, false)
	defer s.close()
	h := s.handler("test")
	request := func(body string) int {
		r := httptest.NewRequest("POST", "/v1/retune", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer test")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if request(`{"frequency_hz":1,"expected_generation":1}`) != 422 {
		t.Fatal("out of range")
	}
	result := make(chan int, 2)
	for range 2 {
		go func() { result <- request(`{"frequency_hz":7100000,"expected_generation":1}`) }()
	}
	a, b := <-result, <-result
	if a+b != 609 || s.status.Generation != 2 {
		t.Fatal(a, b, s.status)
	}
}
