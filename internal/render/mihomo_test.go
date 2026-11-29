package render

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/feerichnii/route_to_hell/internal/rules"
)

var testProxy = &Proxy{Host: "proxy.example", Port: 8080, Username: "u", Password: "p"}

func egressViaProxy() *rules.File {
	f := rules.Seed(rules.RoleEgress)
	f.Rules = []rules.Rule{{Match: rules.MatchDomainSuffix, Value: "example.com", Outbound: rules.OutProxy}}
	return f
}

type parsed struct {
	RedirPort   int    `yaml:"redir-port"`
	TProxyPort  int    `yaml:"tproxy-port"`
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
	out, err := Render(egressViaProxy(), Options{Proxy: testProxy})
	if err != nil {
		t.Fatal(err)
	}
	p := mustParse(t, out)

	// весь трафик приходит через ssh -L в SOCKS5: прозрачных входов нет
	if p.SocksPort != DefaultSocksPort || p.RedirPort != 0 || p.TProxyPort != 0 || p.RoutingMark != 0 {
		t.Fatalf("socks=%d redir=%d tproxy=%d routing-mark=%d", p.SocksPort, p.RedirPort, p.TProxyPort, p.RoutingMark)
	}
	if p.BindAddress != "127.0.0.1" || p.AllowLAN {
		t.Fatalf("прокси не должен слушать наружу: bind=%s allow-lan=%v", p.BindAddress, p.AllowLAN)
	}
	if !p.Sniffer.Enable || !p.Sniffer.Override {
		t.Fatalf("sniffer должен быть включён с override-destination: %+v", p.Sniffer)
	}
	if len(p.Proxies) != 1 || p.Proxies[0]["type"] != "http" || p.Proxies[0]["name"] != "proxy" {
		t.Fatalf("proxies: %v", p.Proxies)
	}
	if p.Rules[0] != "DOMAIN-SUFFIX,example.com,proxy" {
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
	if _, err := Render(egressViaProxy(), Options{}); err == nil || !strings.Contains(err.Error(), "прокси не задан") {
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
	if p.SocksPort != DefaultSocksPort || p.RedirPort != 0 || p.BindAddress != "127.0.0.1" {
		t.Fatalf("ingress: socks=%d redir=%d bind=%s", p.SocksPort, p.RedirPort, p.BindAddress)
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

func TestRenderCustomSocksPort(t *testing.T) {
	out, err := Render(rules.Seed(rules.RoleEgress), Options{SocksPort: 21080})
	if err != nil {
		t.Fatal(err)
	}
	if p := mustParse(t, out); p.SocksPort != 21080 {
		t.Fatalf("socks-port=%d", p.SocksPort)
	}
}

func TestRenderCIDR(t *testing.T) {
	f := rules.Seed(rules.RoleEgress)
	f.Rules = []rules.Rule{
		{Match: rules.MatchIPCIDR, Value: "203.0.113.0/24", Outbound: rules.OutProxy},
		{Match: rules.MatchIPCIDR, Value: "2001:db8::/32", Outbound: rules.OutDirect},
		{Match: rules.MatchIPCIDR, Value: "10.1.2.3/8", Outbound: rules.OutDirect},
	}
	out, err := Render(f, Options{Proxy: testProxy})
	if err != nil {
		t.Fatal(err)
	}
	got := mustParse(t, out).Rules
	want := []string{
		"IP-CIDR,203.0.113.0/24,proxy,no-resolve",
		"IP-CIDR6,2001:db8::/32,DIRECT,no-resolve",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"MATCH,DIRECT",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rules:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
