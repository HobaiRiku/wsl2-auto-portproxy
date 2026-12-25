package controller

import (
	"context"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/registry"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/proxy"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

func TestPlanDefaultsToIPv4Only(t *testing.T) {
	s := service.Snapshot{IP: "172.20.1.2", Ports: []service.Port{{Type: "tcp", Port: 22}}}
	if got := Plan(config.Config{}, s); len(got) != 1 || got[0].ID() != "tcp/0.0.0.0:22" {
		t.Fatalf("%+v", got)
	}
	c := config.Config{ListenAddress: config.ListenAddresses{"0.0.0.0", "::"}}
	got := Plan(c, s)
	if len(got) != 2 || got[0].ID() != "tcp/0.0.0.0:22" || got[1].ID() != "tcp/[::]:22" || got[1].Target != "172.20.1.2:22" {
		t.Fatalf("%+v", got)
	}
	if d := Explain(c, s); len(d) != 1 || len(d[0].Local) != 1 {
		t.Fatalf("%+v", d)
	}
}

// One listen address failing must not stop or restart the other.
func TestListenAddressesFailSeparately(t *testing.T) {
	if err := proxy.CheckIPv6(); err != nil {
		t.Skip("no IPv6:", err)
	}
	for _, c := range []struct{ name, occupy, other, failed, ok, reason string }{
		{"IPv6 port taken", "[::]", "::", "[::]", "127.0.0.1", ""},
		{"IPv4 port taken", "127.0.0.1", "::", "127.0.0.1", "[::]", ""},
		{"IPv6 address missing", "", "2001:db8::1", "[2001:db8::1]", "127.0.0.1", "not an address of this PC"},
	} {
		t.Run(c.name, func(t *testing.T) {
			network, address := "tcp4", "127.0.0.1:0"
			if c.occupy == "[::]" {
				network, address = "tcp6", "[::]:0"
			}
			occupied, err := net.Listen(network, address)
			if err != nil {
				t.Fatal(err)
			}
			defer occupied.Close()
			port := strconv.Itoa(occupied.Addr().(*net.TCPAddr).Port)
			if c.occupy == "" {
				occupied.Close()
			}
			r := registry.New(filepath.Join(t.TempDir(), "config.json"))
			doc, _, _ := r.Snapshot()
			if _, err := r.Replace(doc.Revision, []byte(`{"onlyPredefined":true,"listenAddress":["127.0.0.1","`+c.other+`"],"predefined":{"tcp":["`+port+`:22"]}}`)); err != nil {
				t.Fatal(err)
			}
			ctl := New(r, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
			defer ctl.Stop()
			now := time.Now()
			state := service.Snapshot{State: "running", NetworkMode: "nat", IP: "127.0.0.1", Ports: []service.Port{{Type: "tcp", Port: 22}}}
			ctl.Reconcile(context.Background(), state, nil, now)
			status := ctl.Status()
			byListen := map[string]ProxyStatus{}
			for _, p := range status.Proxies {
				byListen[p.Listen] = p
			}
			failed, ok := byListen[c.failed+":"+port], byListen[c.ok+":"+port]
			if failed.State != "blocked" || failed.Error == "" || !strings.Contains(failed.Error, c.reason) || ok.State != "active" || status.Discovered[0].Decision != "partial" {
				t.Fatalf("%+v", status)
			}
			if c.occupy == "" {
				return
			}
			before := ctl.resources[ok.ID].proxy
			occupied.Close()
			ctl.Reconcile(context.Background(), state, nil, now.Add(2*time.Second))
			status = ctl.Status()
			if status.Discovered[0].Decision != "forwarded" || ctl.resources[ok.ID].proxy != before {
				t.Fatalf("did not recover alone: %+v", status)
			}
		})
	}
}
