package api

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/controller"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/hvfirewall"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/logbuffer"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/netmode"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/registry"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

func testServer(t *testing.T) (*httptest.Server, *registry.Registry) {
	t.Helper()
	r := registry.New(filepath.Join(t.TempDir(), "config.json"))
	c := controller.New(r, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	server := httptest.NewUnstartedServer(nil)
	port := server.Listener.Addr().(*net.TCPAddr).Port
	server.Config.Handler = New(Options{Registry: r, Controller: c, Logs: &logbuffer.Buffer{}, Port: port, Web: http.NotFoundHandler()})
	server.Start()
	t.Cleanup(server.Close)
	return server, r
}
func request(t *testing.T, server *httptest.Server, method, path, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	return response
}
func TestLoopbackNeedsNoLogin(t *testing.T) {
	server, _ := testServer(t)
	for _, path := range []string{"/api/status", "/api/config", "/api/logs", "/api/distros"} {
		if response := request(t, server, "GET", path, ""); response.StatusCode != 200 {
			t.Fatalf("%s: %d", path, response.StatusCode)
		}
	}
	if response := request(t, server, "POST", "/api/session", "{}"); response.StatusCode != 404 && response.StatusCode != 405 {
		t.Fatalf("session endpoint still served: %d", response.StatusCode)
	}
}
func TestNetworkIsReadOnly(t *testing.T) {
	r := registry.New(filepath.Join(t.TempDir(), "config.json"))
	c := controller.New(r, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	server := httptest.NewUnstartedServer(nil)
	port := server.Listener.Addr().(*net.TCPAddr).Port
	server.Config.Handler = New(Options{Registry: r, Controller: c, Logs: &logbuffer.Buffer{}, Port: port, Web: http.NotFoundHandler(), Network: func(s service.Snapshot) netmode.Report {
		return netmode.Report{WSLState: s.State, Effective: "unknown", Status: "unknown"}
	}})
	server.Start()
	t.Cleanup(server.Close)
	body, _ := io.ReadAll(request(t, server, "GET", "/api/network", "").Body)
	if !bytes.Contains(body, []byte(`"status":"unknown"`)) || !bytes.Contains(body, []byte(`"commands":{"mirrored":".\\wslpp.exe network set mirrored","nat":".\\wslpp.exe network set nat","restore":".\\wslpp.exe network restore"}`)) {
		t.Fatalf("%s", body)
	}
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		if response := request(t, server, method, "/api/network", "{}"); response.StatusCode != 404 && response.StatusCode != 405 {
			t.Fatalf("%s: %d", method, response.StatusCode)
		}
	}
}

// The API has no login, so no route may write to the firewall or start an
// elevated process. Config remains the only thing it can change.
func TestOnlyConfigCanBeWritten(t *testing.T) {
	r := registry.New(filepath.Join(t.TempDir(), "config.json"))
	c := controller.New(r, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	refreshes := []bool{}
	server := httptest.NewUnstartedServer(nil)
	port := server.Listener.Addr().(*net.TCPAddr).Port
	server.Config.Handler = New(Options{Registry: r, Controller: c, Logs: &logbuffer.Buffer{}, Port: port, Web: http.NotFoundHandler(), Firewall: func(_ context.Context, refresh bool) hvfirewall.View {
		refreshes = append(refreshes, refresh)
		return hvfirewall.View{State: "unreadable", Error: "denied"}
	}})
	server.Start()
	t.Cleanup(server.Close)
	body, _ := io.ReadAll(request(t, server, "GET", "/api/ports?refresh=1", "").Body)
	if !bytes.Contains(body, []byte(`"mode":"","ports":[],"firewall":{"state":"unreadable","error":"denied"`)) || !slices.Equal(refreshes, []bool{true}) {
		t.Fatalf("%s %v", body, refreshes)
	}
	for _, path := range []string{"health", "status", "distros", "network", "network/set", "network/nat", "network/mirrored", "network/restore", "ports", "ports/allow", "ports/revoke", "ports/clean", "ports/tcp/8080", "firewall", "firewall/rules", "rules", "port", "elevate", "logs", ""} {
		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
			if response := request(t, server, method, "/api/"+path, "{}"); response.StatusCode != 404 && response.StatusCode != 405 {
				t.Errorf("%s /api/%s: %d", method, path, response.StatusCode)
			}
		}
	}
	if len(refreshes) != 1 {
		t.Errorf("a write method reached the firewall: %v", refreshes)
	}
	source, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`HandleFunc\("([A-Z]+) ([^"]+)"`).FindAllSubmatch(source, -1)
	writes := []string{}
	for _, route := range routes {
		if string(route[1]) != "GET" {
			writes = append(writes, string(route[1])+" "+string(route[2]))
		}
	}
	if len(routes) < 8 || !slices.Equal(writes, []string{"PUT /api/config"}) {
		t.Errorf("%d routes, writing: %v", len(routes), writes)
	}
	for _, word := range []string{"hvfirewall.Manager", "windowsservice", "os/exec"} {
		if bytes.Contains(source, []byte(word)) {
			t.Errorf("the API must not use %s", word)
		}
	}
}
func TestConfigValidationAndRevisionConflict(t *testing.T) {
	server, r := testServer(t)
	doc, _, _ := r.Snapshot()
	bad := `{"revision":"` + doc.Revision + `","config":{"predefined":{"tcp":["22"]}}}`
	if response := request(t, server, "PUT", "/api/config", bad); response.StatusCode != 400 {
		t.Fatal(response.StatusCode)
	}
	body := `{"revision":"` + doc.Revision + `","config":{"onlyPredefined":true}}`
	if response := request(t, server, "PUT", "/api/config", body); response.StatusCode != 200 {
		t.Fatal(response.StatusCode)
	}
	if response := request(t, server, "PUT", "/api/config", body); response.StatusCode != 409 {
		t.Fatal("stale update accepted")
	}
	current, _, _ := r.Snapshot()
	if !current.Config.OnlyPredefined {
		t.Fatal("configuration not saved")
	}
}
func TestOriginHostAndPeerChecks(t *testing.T) {
	server, _ := testServer(t)
	for _, kind := range []string{"origin", "host"} {
		req, _ := http.NewRequest("GET", server.URL+"/api/health", nil)
		if kind == "origin" {
			req.Header.Set("Origin", "http://evil.example")
		} else {
			req.Host = "evil.example:47831"
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 403 {
			t.Fatalf("accepted %s", kind)
		}
	}
	port := server.Listener.Addr().(*net.TCPAddr).Port
	req := httptest.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(port)+"/api/health", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	recorder := httptest.NewRecorder()
	server.Config.Handler.ServeHTTP(recorder, req)
	if recorder.Code != 403 {
		t.Fatal("trusted spoofed proxy header")
	}
}
