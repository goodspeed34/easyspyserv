// Package control serializes hardware changes across shared capture epochs.
package control

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"easyspyserv/internal/server"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

type Status struct {
	Center     uint32 `json:"frequency_hz"`
	Rate       uint32 `json:"sample_rate"`
	Generation uint64 `json:"generation"`
	Blocks     uint64 `json:"blocks"`
	State      string `json:"state"`
	Retunable  bool   `json:"retunable"`
	Low        uint32 `json:"min_hz"`
	High       uint32 `json:"max_hz"`
	Clients    int    `json:"max_clients"`
}
type station struct {
	ctx     context.Context
	mu      sync.Mutex
	source  server.Config
	current server.Config
	epoch   context.Context
	cancel  context.CancelFunc
	clients sync.WaitGroup
	status  Status
}

func (s *station) close() {
	if s.cancel != nil {
		s.cancel()
		s.current.Wait()
		s.clients.Wait()
		s.cancel = nil
	}
}
func (s *station) open(hz uint32, verify bool) error {
	c := s.source
	c.Frequency = hz
	s.epoch, s.cancel = context.WithCancel(s.ctx)
	s.current = c.Shared(s.epoch)
	if verify {
		timer := time.AfterFunc(6*time.Second, s.cancel)
		e := s.current.Prime(s.epoch)
		if !timer.Stop() || e != nil {
			s.close()
			return errors.New("capture not ready")
		}
	}
	s.status.Generation++
	s.status.Center = hz
	s.status.State = "ready"
	return nil
}
func (s *station) serve(conn net.Conn, slots chan struct{}) {
	if !s.mu.TryLock() {
		conn.Close()
		return
	}
	defer s.mu.Unlock()
	if s.cancel == nil || s.ctx.Err() != nil {
		conn.Close()
		return
	}
	select {
	case slots <- struct{}{}:
	default:
		conn.Close()
		return
	}
	ctx, c := s.epoch, s.current
	s.clients.Add(1)
	go func() {
		defer s.clients.Done()
		defer func() { <-slots }()
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		defer stop()
		c.Serve(conn)
	}()
}
func (s *station) handler(token string) http.Handler {
	want := sha256.Sum256([]byte("Bearer " + token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if token == "" || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		var req struct {
			Center   uint32 `json:"frequency_hz"`
			Expected uint64 `json:"expected_generation"`
		}
		change := r.URL.Path == "/v1/retune" && r.Method == "POST"
		if change {
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
			d.DisallowUnknownFields()
			if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || req.Center == 0 {
				http.Error(w, "invalid request", 400)
				return
			}
		} else if r.Method != "GET" || r.URL.Path != "/v1/health" && r.URL.Path != "/v1/receiver" {
			http.NotFound(w, r)
			return
		}
		if !s.mu.TryLock() {
			http.Error(w, "busy", 409)
			return
		}
		code := 200
		if change {
			switch {
			case req.Expected != s.status.Generation:
				code = 409
			case !s.status.Retunable || req.Center < s.status.Low || req.Center > s.status.High:
				code = 422
			case req.Center != s.status.Center || s.cancel == nil:
				old := s.status.Center
				s.close()
				if s.open(req.Center, true) != nil {
					code = 503
					if s.open(old, true) != nil {
						s.status.State = "failed"
						s.status.Center = 0
					}
				}
			}
		}
		snapshot := s.status
		if s.cancel != nil {
			snapshot.Blocks = s.current.Blocks()
		}
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(snapshot)
	})
}
func Run(parent context.Context, l net.Listener, c server.Config, max int, fixed bool, addr, cert, key, token string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || token == "" || (cert == "") != (key == "") || cert == "" && !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("control requires token and TLS outside loopback")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	lo, hi, _ := c.Limits()
	s := &station{ctx: ctx, source: c, status: Status{Rate: c.Rate, Low: lo, High: hi, Clients: max, Retunable: !fixed && c.Device != "wav" && c.Device != "exec"}}
	if err = s.open(c.Frequency, false); err != nil {
		return err
	}
	api := http.Server{Handler: s.handler(token), ReadTimeout: 4 * time.Second, WriteTimeout: 16 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
	done := make(chan error, 1)
	go func() {
		var e error
		if cert != "" {
			e = api.ServeTLS(ln, cert, key)
		} else {
			e = api.Serve(ln)
		}
		done <- e
		cancel()
	}()
	context.AfterFunc(ctx, func() { l.Close() })
	slots := make(chan struct{}, max)
	for {
		conn, e := l.Accept()
		if e != nil {
			if ctx.Err() == nil {
				err = e
			}
			break
		}
		s.serve(conn, slots)
	}
	cancel()
	api.Close()
	s.mu.Lock()
	s.close()
	s.mu.Unlock()
	if e := <-done; e != nil && e != http.ErrServerClosed {
		return e
	}
	return err
}
