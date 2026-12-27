package controller

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/registry"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

func TestMirroredReportsPortsWithoutProxying(t *testing.T) {
	r := registry.New(filepath.Join(t.TempDir(), "config.json"))
	doc, _, _ := r.Snapshot()
	if _, err := r.Replace(doc.Revision, []byte(`{"listenAddress":"127.0.0.1","onlyPredefined":true,"predefined":{"tcp":["47999:9000"]}}`)); err != nil {
		t.Fatal(err)
	}
	c := New(r, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	defer c.Stop()
	now := time.Now()
	nat := service.Snapshot{State: "running", NetworkMode: "nat", IP: "127.0.0.1", Ports: []service.Port{{Type: "tcp", Port: 9000}}}
	mirrored := service.Snapshot{State: "running", NetworkMode: "mirrored", Listeners: []service.Listener{{Protocol: "tcp", Address: "0.0.0.0", Port: 8080}},
		Host: service.Host{Listeners: []service.WindowsListener{{Protocol: "tcp", Address: netip.MustParseAddr("0.0.0.0"), Port: 9000, PID: 900, Process: "node.exe"}}}}

	c.Reconcile(context.Background(), nat, nil, now)
	if s := c.Status(); len(s.Proxies) != 1 || s.Mirrored != nil {
		t.Fatalf("NAT: %+v", s)
	}
	c.Reconcile(context.Background(), mirrored, nil, now.Add(time.Second))
	s := c.Status()
	if len(s.Proxies) != 0 || len(s.Discovered) != 0 || s.Mirrored == nil || len(s.Mirrored.Ports) != 2 || s.Mirrored.Ports[0].Verdict != "firewall-not-checked" || s.Mirrored.Ports[1].Verdict != "not-listening" {
		t.Fatalf("mirrored: %+v", s)
	}
	c.Reconcile(context.Background(), service.Snapshot{}, errors.New("scan failed"), now.Add(2*time.Second))
	if s := c.Status(); s.Mirrored != nil {
		t.Fatalf("old ports kept after a failed scan: %+v", s.Mirrored)
	}
	c.Reconcile(context.Background(), nat, nil, now.Add(3*time.Second))
	if s := c.Status(); len(s.Proxies) != 1 || s.Mirrored != nil {
		t.Fatalf("back to NAT: %+v", s)
	}
}
