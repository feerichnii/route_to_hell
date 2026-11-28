package render

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/feerichnii/route_to_hell/internal/rules"
)

var testProxy = &Proxy{Host: "geo.iproyal.com", Port: 12321, Username: "u", Password: "p"}

type parsed struct {
	RedirPort   int    `yaml:"redir-port"`
	SocksPort   int    `yaml:"socks-port"`
	RoutingMark int    `yaml:"routing-mark"`
	BindAddress string `yaml:"bind-address"`
	AllowLAN    bool   `yaml:"allow-lan"`
	Sniffer     struct {
		Enable   bool `yaml:"enable"`
		Override bool `yaml:"override-destination"`
	} `yaml:"sniffer"`
	Proxies []map[string]any `yaml:"proxies"`
	Rules   []string         `yaml:"rules"`
}

func mustParse(t *testing.T, b []byte) parsed {
	t.Helper()
	var p parsed
	if err := yaml.Unmarshal(b, &p); err != nil {
		t.Fatalf("невалидный YAML: %v\n%s", err, b)
	}
	return p
}

func TestRenderEgress(t *testing.T) {
	out, err := Render(rules.Seed(rules.RoleEgress), Options{IPRoyal: testProxy})
	if err != nil {
		t.Fatal(err)
	}
	p := mustParse(t, out)

	if p.RedirPort != DefaultRedirPort || p.RoutingMark != DefaultRoutingMark {
		t.Fatalf("redir-port=%d routing-mark=%d", p.RedirPort, p.RoutingMark)
	}
	if p.BindAddress != "127.0.0.1" || p.AllowLAN {
		t.Fatalf("прокси не должен слушать наружу: bind=%s allow-lan=%v", p.BindAddress, p.AllowLAN)
	}
	// ключевое: без override-destination CONNECT в IPRoyal пойдёт по IP и получит deny
	if !p.Sniffer.Enable || !p.Sniffer.Override {
		t.Fatalf("sniffer должен быть включён с override-destination: %+v", p.Sniffer)
	}
	if len(p.Proxies) != 1 || p.Proxies[0]["type"] != "http" || p.Proxies[0]["name"] != "iproyal" {
		t.Fatalf("proxies: %v", p.Proxies)
	}
	if p.Rules[0] != "DOMAIN-SUFFIX,chatgpt.com,iproyal" {
		t.Fatalf("первое правило: %q", p.Rules[0])
	}
	if last := p.Rules[len(p.Rules)-1]; last != "MATCH,DIRECT" {
		t.Fatalf("последнее правило: %q", last)
	}
}

func TestRenderDomainMatch(t *testing.T) {
	f := rules.Seed(rules.RoleEgress)
	f.Rules = []rules.Rule{{Match: rules.MatchDomain, Value: "example.org", Outbound: rules.OutDirect}}
	out, err := Render(f, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := mustParse(t, out).Rules[0]; got != "DOMAIN,example.org,DIRECT" {
		t.Fatalf("правило: %q", got)
	}
}

func TestRenderMissingProxyFails(t *testing.T) {
	if _, err := Render(rules.Seed(rules.RoleEgress), Options{}); err == nil || !strings.Contains(err.Error(), "прокси не задан") {
		t.Fatalf("ожидалась ошибка про прокси, got %v", err)
	}
}

func TestRenderIngress(t *testing.T) {
	f := rules.Seed(rules.RoleIngress)
	f.Rules = append(f.Rules, rules.Rule{Match: rules.MatchDomainSuffix, Value: "ru", Outbound: rules.OutDirect})
	out, err := Render(f, Options{EgressSocks: "127.0.0.1:16154"})
	if err != nil {
		t.Fatal(err)
	}
	p := mustParse(t, out)
	if p.SocksPort != DefaultSocksPort || p.RedirPort != 0 {
		t.Fatalf("ingress: socks=%d redir=%d", p.SocksPort, p.RedirPort)
	}
	if len(p.Proxies) != 1 || p.Proxies[0]["type"] != "socks5" || p.Proxies[0]["port"] != 16154 {
		t.Fatalf("proxies: %v", p.Proxies)
	}
	if p.Rules[0] != "DOMAIN-SUFFIX,ru,DIRECT" || p.Rules[len(p.Rules)-1] != "MATCH,egress" {
		t.Fatalf("rules: %v", p.Rules)
	}
}

func TestRenderBadEgressAddr(t *testing.T) {
	if _, err := Render(rules.Seed(rules.RoleIngress), Options{EgressSocks: "bad"}); err == nil {
		t.Fatal("ожидалась ошибка адреса egress")
	}
}

func TestRenderIngressDotSuffixNormalized(t *testing.T) {
	f := rules.Seed(rules.RoleIngress)
	f.Rules = []rules.Rule{{Match: rules.MatchDomainSuffix, Value: ".ru", Outbound: rules.OutDirect}}
	out, err := Render(f, Options{EgressSocks: "127.0.0.1:16154"})
	if err != nil {
		t.Fatal(err)
	}
	if got := mustParse(t, out).Rules[0]; got != "DOMAIN-SUFFIX,ru,DIRECT" {
		t.Fatalf("правило: %q", got)
	}
}

func TestRenderRejectsCommaInjection(t *testing.T) {
	f := rules.Seed(rules.RoleEgress)
	f.Rules = []rules.Rule{{Match: rules.MatchDomainSuffix, Value: "evil.com,REJECT", Outbound: rules.OutDirect}}
	if _, err := Render(f, Options{}); err == nil {
		t.Fatal("значение с запятой не должно рендериться")
	}
}
