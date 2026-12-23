package control

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/election"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
)

// Backend defines the engine capabilities exposed over the Unix control socket.
type Backend interface {
	Status() StatusResponse
	Events(limit int) []election.VoterEvent
	SuggestedEndpoints() EndpointsResponse
	ListTokens() []store.TokenView
	CreateToken(alias, endpoint string) (store.TokenView, string, error)
	SetTokenStatus(tokenID, status string) (store.TokenView, error)
	DeleteToken(tokenID string) error
	ForceReleaseLease(triggerKey string) (bool, *election.LeaseSnapshot)
	ReloadFromDisk() (ReloadResponse, error)
	AnnounceNow() AnnounceResponse
}

// Server serves HTTP/JSON over a local Unix Domain Socket with 0660 permissions.
type Server struct {
	socketPath string
	backend    Backend
	listener   net.Listener
	httpServer *http.Server
}

// NewServer constructs a Unix socket control server.
func NewServer(socketPath string, backend Backend) *Server {
	return &Server{
		socketPath: socketPath,
		backend:    backend,
	}
}

// Start creates the Unix socket and begins serving requests in a background goroutine.
func (s *Server) Start() error {
	if strings.TrimSpace(s.socketPath) == "" {
		return errors.New("control socket path cannot be empty")
	}
	if err := os.MkdirAll(filepath.Dir(s.socketPath), 0o750); err != nil {
		return err
	}
	// Remove stale socket left behind by an unclean crash.
	if err := os.Remove(s.socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	ln, err := net.Listen("unix", s.socketPath)
	if err != nil {
		return err
	}
	if err := os.Chmod(s.socketPath, 0o660); err != nil {
		_ = ln.Close()
		return err
	}

	s.listener = ln
	s.httpServer = &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
	}

	go func() {
		_ = s.httpServer.Serve(ln)
	}()
	return nil
}

// Close shuts down the Unix socket server and removes the socket file.
func (s *Server) Close(ctx context.Context) error {
	var err error
	if s.httpServer != nil {
		err = s.httpServer.Shutdown(ctx)
	}
	if s.socketPath != "" {
		_ = os.Remove(s.socketPath)
	}
	return err
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", s.handleStatus)
	mux.HandleFunc("/v1/events", s.handleEvents)
	mux.HandleFunc("/v1/endpoints", s.handleEndpoints)
	mux.HandleFunc("/v1/tokens", s.handleTokens)
	mux.HandleFunc("/v1/tokens/", s.handleTokenByID)
	mux.HandleFunc("/v1/leases/", s.handleLease)
	mux.HandleFunc("/v1/reload", s.handleReload)
	mux.HandleFunc("/v1/announce", s.handleAnnounce)
	return mux
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.backend.Status())
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	writeJSON(w, http.StatusOK, s.backend.Events(limit))
}

func (s *Server) handleEndpoints(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.backend.SuggestedEndpoints())
}

func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.backend.ListTokens())
	case http.MethodPost:
		var req CreateTokenRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		tok, joinTok, err := s.backend.CreateToken(req.Alias, req.Endpoint)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, CreateTokenResponse{
			Token:     tok,
			JoinToken: joinTok,
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleTokenByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/tokens/")
	if rest == "" {
		writeErr(w, http.StatusNotFound, "missing token id")
		return
	}
	if strings.HasSuffix(rest, "/status") && r.Method == http.MethodPatch {
		tokenID := strings.TrimSuffix(rest, "/status")
		var req SetTokenStatusRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid request body")
			return
		}
		view, err := s.backend.SetTokenStatus(tokenID, req.Status)
		if err != nil {
			writeStoreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, view)
		return
	}
	if !strings.Contains(rest, "/") && r.Method == http.MethodDelete {
		if err := s.backend.DeleteToken(rest); err != nil {
			writeStoreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
		return
	}
	writeErr(w, http.StatusMethodNotAllowed, "unsupported method or route")
}

func (s *Server) handleLease(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/v1/leases/")
	if !strings.HasSuffix(rest, "/release") {
		writeErr(w, http.StatusNotFound, "unknown lease action")
		return
	}
	triggerKey := strings.TrimSuffix(rest, "/release")
	if strings.TrimSpace(triggerKey) == "" {
		writeErr(w, http.StatusBadRequest, "missing trigger_key")
		return
	}
	released, prev := s.backend.ForceReleaseLease(triggerKey)
	writeJSON(w, http.StatusOK, ReleaseLeaseResponse{
		TriggerKey: triggerKey,
		Released:   released,
		Previous:   prev,
	})
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	res, err := s.backend.ReloadFromDisk()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAnnounce(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.backend.AnnounceNow())
}

func writeStoreErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrTokenNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrInvalidStatus):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"detail": msg})
}
