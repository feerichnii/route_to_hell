package render

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/feerichnii/route_to_hell/internal/rules"
)

var testProxy = &Proxy{Host: "geo.iproyal.com", Port: 12321, Username: "u", Password: "p"}

func TestRenderEgressRoutesByDomain(t *testing.T) {
	f := rules.Seed(rules.RoleEgress)
	out, err := Render(f, Options{IPRoyal: testProxy})
	if err != nil {
		t.Fatal(err)
	}

	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
		Route     struct {
			Rules []map[string]any `json:"rules"`
			Final string           `json:"final"`
		} `json:"route"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("невалидный JSON: %v", err)
	}
	if cfg.Route.Final != rules.OutDirect {
		t.Fatalf("final = %q, want direct", cfg.Route.Final)
	}

	var iproyal map[string]any
	for _, o := range cfg.Outbounds {
		if o["tag"] == rules.OutIPRoyal {
			iproyal = o
		}
	}
	if iproyal == nil {
		t.Fatal("нет outbound iproyal")
	}
	if iproyal["type"] != "http" || iproyal["server"] != "geo.iproyal.com" || iproyal["server_port"].(float64) != 12321 {
		t.Fatalf("неверный iproyal outbound: %v", iproyal)
	}

	if len(cfg.Route.Rules) != len(f.Rules) {
		t.Fatalf("правил %d, want %d", len(cfg.Route.Rules), len(f.Rules))
	}
	first := cfg.Route.Rules[0]
	if first["outbound"] != rules.OutIPRoyal {
		t.Fatalf("первое правило: %v", first)
	}
	if _, ok := first["domain_suffix"]; !ok {
		t.Fatalf("ожидался domain_suffix: %v", first)
	}
}

func TestRenderMissingProxyFails(t *testing.T) {
	f := rules.Seed(rules.RoleEgress)
	if _, err := Render(f, Options{}); err == nil || !strings.Contains(err.Error(), "прокси не задан") {
		t.Fatalf("ожидалась ошибка про прокси, got %v", err)
	}
}

func TestRenderIngressEgressSocks(t *testing.T) {
	f := rules.Seed(rules.RoleIngress)
	f.Rules = append(f.Rules, rules.Rule{Match: rules.MatchDomainSuffix, Value: "ru", Outbound: rules.OutDirect})
	out, err := Render(f, Options{EgressSocks: "127.0.0.1:16154"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"server_port": 16154`) || !strings.Contains(string(out), `"type": "socks"`) {
		t.Fatalf("нет socks outbound egress:\n%s", out)
	}
}

func TestRenderBadEgressAddr(t *testing.T) {
	f := rules.Seed(rules.RoleIngress)
	if _, err := Render(f, Options{EgressSocks: "bad"}); err == nil {
		t.Fatal("ожидалась ошибка адреса egress")
	}
}
