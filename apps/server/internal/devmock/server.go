package devmock

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"time"
)

// Server is a running loopback mock. Close stops it (and any background
// loops it owns); URL is its http:// origin.
type Server struct {
	HTTP   *http.Server
	Addr   string // host:port actually bound
	URL    string
	closed chan struct{}
	extra  func()
}

// Closed is closed when Close is called (Python's `closed` event).
func (s *Server) Closed() <-chan struct{} { return s.closed }

// Port is the bound TCP port.
func (s *Server) Port() int {
	_, port, _ := net.SplitHostPort(s.Addr)
	n, _ := strconv.Atoi(port)
	return n
}

// Close stops background loops and the HTTP server immediately.
func (s *Server) Close() error {
	select {
	case <-s.closed:
		return nil
	default:
	}
	close(s.closed)
	if s.extra != nil {
		s.extra()
	}
	return s.HTTP.Close()
}

// Shutdown stops background loops and gracefully shuts the server down.
func (s *Server) Shutdown(ctx context.Context) error {
	select {
	case <-s.closed:
	default:
		close(s.closed)
		if s.extra != nil {
			s.extra()
		}
	}
	return s.HTTP.Shutdown(ctx)
}

// serve listens on addr (use "127.0.0.1:0" for any free port) and serves h.
// Mocks must only ever bind loopback addresses.
func serve(addr string, h http.Handler) (*Server, error) {
	return newServer().listen(addr, h)
}

func newServer() *Server { return &Server{closed: make(chan struct{})} }

func (s *Server) listen(addr string, h http.Handler) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s.HTTP = &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	s.Addr, s.URL = ln.Addr().String(), "http://"+ln.Addr().String()
	go func() { _ = s.HTTP.Serve(ln) }()
	return s, nil
}

// StartVolumio serves the mock Volumio REST API (VolumioHandler) on addr.
func StartVolumio(addr string) (*Server, error) { return serve(addr, VolumioHandler()) }
