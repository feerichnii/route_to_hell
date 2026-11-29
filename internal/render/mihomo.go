// Package render превращает правила в конфиг mihomo (Clash Meta).
//
// Обе роли принимают трафик одинаково: SOCKS5 на 127.0.0.1, куда приходит
// ssh -L (Mac → ingress, ingress → egress). Клиенты (Surge, браузер) передают
// в SOCKS5 имя хоста, поэтому правила по домену срабатывают без sniffing,
// а CONNECT в IPRoyal уходит по имени. Sniffer с override-destination
// оставлен как страховка для клиентов, которые всё же присылают голый IP:
// IPRoyal отказывает в CONNECT по IP для части адресов Cloudflare.
package render

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"gopkg.in/yaml.v3"

	"github.com/feerichnii/route_to_hell/internal/rules"
)

// Proxy — HTTP-прокси IPRoyal (CONNECT по имени хоста).
type Proxy struct {
	Host     string
	Port     int
	Username string
	Password string
}

// Options — входные данные для рендера.
type Options struct {
	IPRoyal     *Proxy // egress: прокси iproyal
	EgressSocks string // ingress: адрес SOCKS5 egress (конец ssh -L), например 127.0.0.1:16154
	SocksPort   int    // SOCKS5-вход mihomo на 127.0.0.1; 0 — DefaultSocksPort
}

const DefaultSocksPort = 1080

type proxyEntry struct {
	Name     string `yaml:"name"`
	Type     string `yaml:"type"`
	Server   string `yaml:"server"`
	Port     int    `yaml:"port"`
	Username string `yaml:"username,omitempty"`
	Password string `yaml:"password,omitempty"`
}

type sniffPorts struct {
	Ports []int `yaml:"ports"`
}

type sniffer struct {
	Enable              bool                  `yaml:"enable"`
	OverrideDestination bool                  `yaml:"override-destination"`
	ForceDNSMapping     bool                  `yaml:"force-dns-mapping"`
	ParsePureIP         bool                  `yaml:"parse-pure-ip"`
	Sniff               map[string]sniffPorts `yaml:"sniff"`
}

type config struct {
	Mode        string       `yaml:"mode"`
	LogLevel    string       `yaml:"log-level"`
	AllowLAN    bool         `yaml:"allow-lan"`
	BindAddress string       `yaml:"bind-address"`
	SocksPort   int          `yaml:"socks-port"`
	Sniffer     sniffer      `yaml:"sniffer"`
	Proxies     []proxyEntry `yaml:"proxies,omitempty"`
	Rules       []string     `yaml:"rules"`
}

// Render строит YAML mihomo из правил.
func Render(f *rules.File, opt Options) ([]byte, error) {
	if err := rules.Validate(f); err != nil {
		return nil, err
	}

	cfg := config{
		Mode:        "rule",
		LogLevel:    "info",
		AllowLAN:    false,
		BindAddress: "127.0.0.1",
		Sniffer: sniffer{
			Enable:              true,
			OverrideDestination: true, // CONNECT в прокси пойдёт по домену из SNI/Host
			ParsePureIP:         true, // подменять и когда клиент пришёл по голому IP
			Sniff: map[string]sniffPorts{
				"TLS":  {Ports: []int{443}},
				"HTTP": {Ports: []int{80}},
			},
		},
	}

	cfg.SocksPort = opt.SocksPort
	if cfg.SocksPort == 0 {
		cfg.SocksPort = DefaultSocksPort
	}

	needed := map[string]bool{f.Default: true}
	for _, r := range f.Rules {
		needed[r.Outbound] = true
	}

	if needed[rules.OutIPRoyal] {
		if opt.IPRoyal == nil {
			return nil, fmt.Errorf("правила используют %s, но прокси не задан", rules.OutIPRoyal)
		}
		cfg.Proxies = append(cfg.Proxies, proxyEntry{
			Name:     rules.OutIPRoyal,
			Type:     "http",
			Server:   opt.IPRoyal.Host,
			Port:     opt.IPRoyal.Port,
			Username: opt.IPRoyal.Username,
			Password: opt.IPRoyal.Password,
		})
	}
	if needed[rules.OutEgress] {
		host, p, err := splitHostPort(opt.EgressSocks)
		if err != nil {
			return nil, fmt.Errorf("правила используют %s, но адрес egress задан неверно: %w", rules.OutEgress, err)
		}
		cfg.Proxies = append(cfg.Proxies, proxyEntry{Name: rules.OutEgress, Type: "socks5", Server: host, Port: p})
	}

	for _, r := range f.Rules {
		cfg.Rules = append(cfg.Rules, ruleLine(r))
	}
	cfg.Rules = append(cfg.Rules, "MATCH,"+target(f.Default))

	return yaml.Marshal(cfg)
}

// ruleLine строит строку правила mihomo. Значение уже проверено rules.Validate.
//
// CIDR-правила рендерятся с no-resolve: они срабатывают только на соединения,
// пришедшие с IP (Telegram, приложения с зашитыми адресами). Без no-resolve
// mihomo резолвил бы каждый домен, дошедший до такого правила, — лишняя
// задержка и DNS-запрос на каждое соединение.
func ruleLine(r rules.Rule) string {
	switch r.Match {
	case rules.MatchDomain:
		return fmt.Sprintf("DOMAIN,%s,%s", r.Value, target(r.Outbound))
	case rules.MatchIPCIDR:
		kind := "IP-CIDR"
		if pfx, err := netip.ParsePrefix(r.Value); err == nil && pfx.Addr().Is6() {
			kind = "IP-CIDR6"
		}
		return fmt.Sprintf("%s,%s,%s,no-resolve", kind, r.Value, target(r.Outbound))
	default:
		return fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", r.Value, target(r.Outbound))
	}
}

// target переводит наш outbound в имя цели mihomo.
func target(out string) string {
	if out == rules.OutDirect {
		return "DIRECT"
	}
	return out
}

func splitHostPort(addr string) (string, int, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, fmt.Errorf("ожидается host:port, получено %q", addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, fmt.Errorf("порт в %q некорректен", addr)
	}
	return host, port, nil
}
