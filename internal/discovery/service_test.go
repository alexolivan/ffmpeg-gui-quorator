package discovery

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alexolivan/ffmpeg-gui-quorator/internal/config"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/crypto"
	"github.com/alexolivan/ffmpeg-gui-quorator/internal/store"
)

func TestBeaconPayloadHasNoSecretsAndAnswersDiscoverQuery(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	view, joinTok, err := st.CreateToken("Node-A", "https://192.168.100.50:9443", "Quorator-Test")
	if err != nil {
		t.Fatalf("CreateToken failed: %v", err)
	}
	parsed, _ := crypto.ParseJoinToken(joinTok)

	// Pick an ephemeral UDP port for test isolation
	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP probe failed: %v", err)
	}
	testPort := probe.LocalAddr().(*net.UDPAddr).Port
	_ = probe.Close()

	cfg := config.DefaultSystemConfig()
	cfg.Witness.Name = "Quorator-Test"
	cfg.Discovery.BeaconEnabled = true
	cfg.Discovery.BeaconPort = testPort
	cfg.Discovery.BeaconIntervalSeconds = 10

	svc := New(Dependencies{
		Store:       st,
		ConfigFn:    func() *config.Config { return cfg },
		DetectIPsFn: func() []string { return []string{"192.168.100.50"} },
		BcastFn:     func() []string { return []string{"127.0.0.1"} },
	})

	payload := svc.BuildBeaconPayload()
	raw, _ := json.Marshal(payload)
	if strings.Contains(string(raw), parsed.SecretKey) || strings.Contains(string(raw), "secret_key") {
		t.Fatalf("beacon payload leaked secret material: %s", string(raw))
	}
	if payload.App != BeaconApp || payload.ProtocolVersion != BeaconProtocolVersion || len(payload.TokenIDs) != 1 || payload.TokenIDs[0] != view.TokenID {
		t.Fatalf("unexpected beacon payload: %+v", payload)
	}

	if err := svc.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer svc.Stop()

	// Send DISCOVER_QUERY and expect unicast beacon reply
	clientConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("client ListenUDP failed: %v", err)
	}
	defer clientConn.Close()
	_ = clientConn.SetReadDeadline(time.Now().Add(3 * time.Second))

	if _, err := clientConn.WriteToUDP([]byte(`{"cmd":"DISCOVER_QUERY"}`), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: testPort}); err != nil {
		t.Fatalf("WriteToUDP query failed: %v", err)
	}

	buf := make([]byte, 4096)
	n, _, err := clientConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("ReadFromUDP reply failed: %v", err)
	}
	var reply BeaconPayload
	if err := json.Unmarshal(buf[:n], &reply); err != nil {
		t.Fatalf("unmarshal reply failed: %v", err)
	}
	if reply.App != BeaconApp || reply.NodeID != st.NodeID() {
		t.Fatalf("unexpected DISCOVER_QUERY reply: %+v", reply)
	}
}

func TestUnicastEncryptedAnnounce(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	view, joinTok, err := st.CreateToken("Contender-1", "https://192.168.100.50:9443", "Quorator-Test")
	if err != nil {
		t.Fatalf("CreateToken failed: %v", err)
	}
	parsed, _ := crypto.ParseJoinToken(joinTok)

	var receivedAction string
	var receivedNodeID string
	var receivedHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != AnnouncePath || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		receivedHeader = r.Header.Get("X-Peer-Key-ID")
		var pkg crypto.EncryptedPackage
		if err := json.NewDecoder(r.Body).Decode(&pkg); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		dec, err := crypto.DecryptPayload(&pkg, parsed.SecretKey, time.Now().UTC(), crypto.DefaultMaxSkew)
		if err != nil {
			http.Error(w, "decrypt failed", http.StatusUnauthorized)
			return
		}
		receivedAction, _ = dec["action"].(string)
		receivedNodeID, _ = dec["node_id"].(string)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"OK"}`))
	}))
	defer srv.Close()

	cfg := config.DefaultSystemConfig()
	cfg.Witness.Name = "Quorator-Test"
	cfg.Discovery.BeaconEnabled = false
	cfg.Discovery.Contenders = []string{srv.URL}

	svc := New(Dependencies{
		Store:       st,
		ConfigFn:    func() *config.Config { return cfg },
		DetectIPsFn: func() []string { return []string{"10.10.10.77"} },
	})

	rep := svc.AnnounceNow()
	if rep.ContendersAttempted != 1 || rep.ContendersSucceeded != 1 || len(rep.Errors) != 0 {
		t.Fatalf("unexpected announce report: %+v", rep)
	}
	if receivedHeader != view.TokenID || receivedAction != "HA_WITNESS_ANNOUNCE" || receivedNodeID != st.NodeID() {
		t.Fatalf("unexpected received announce: hdr=%q action=%q node=%q", receivedHeader, receivedAction, receivedNodeID)
	}
}

func TestUnicastAnnouncePerNodeTokensNoSpurious401(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	tok1, _, err := st.CreateToken("test1", "https://192.168.100.131:9443", "Quorator-Test")
	if err != nil {
		t.Fatalf("CreateToken test1 failed: %v", err)
	}
	tok2, _, err := st.CreateToken("test5", "https://192.168.100.131:9443", "Quorator-Test")
	if err != nil {
		t.Fatalf("CreateToken test5 failed: %v", err)
	}

	makeNode := func(expectedTokenID string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != AnnouncePath || r.Method != http.MethodPost {
				http.NotFound(w, r)
				return
			}
			if r.Header.Get("X-Peer-Key-ID") != expectedTokenID {
				http.Error(w, "unknown token", http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"OK"}`))
		}))
	}

	srv1 := makeNode(tok1.TokenID)
	defer srv1.Close()
	srv2 := makeNode(tok2.TokenID)
	defer srv2.Close()

	cfg := config.DefaultSystemConfig()
	cfg.Witness.Name = "Quorator-Test"
	cfg.Discovery.BeaconEnabled = false
	cfg.Discovery.Contenders = []string{srv1.URL, srv2.URL}

	svc := New(Dependencies{
		Store:       st,
		ConfigFn:    func() *config.Config { return cfg },
		DetectIPsFn: func() []string { return []string{"192.168.100.131"} },
	})

	rep := svc.AnnounceNow()
	if rep.ContendersAttempted != 2 || rep.ContendersSucceeded != 2 || len(rep.Errors) != 0 {
		t.Fatalf("expected 2/2 with zero errors, got %+v", rep)
	}
}
