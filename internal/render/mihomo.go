// Package render превращает правила в конфиг mihomo (Clash Meta).
//
// Почему mihomo, а не sing-box: на egress трафик приходит прозрачно (по IP),
// а IPRoyal отказывает в CONNECT по IP для части адресов Cloudflare. Нужно
// подменить destination на домен из SNI. У mihomo это sniffer.override-destination,
// у sing-box 1.13+ такой опции нет.
package render

import (
	"fmt"
	"net"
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
	EgressSocks string // ingress: адрес SOCKS5 egress, например 127.0.0.1:16154
	InboundPort int    // egress: redir-port, ingress: socks-port; 0 — по умолчанию
	RoutingMark int    // egress: метка сокетов mihomo, чтобы iptables не зацикливал их; 0 — по умолчанию
}

const (
	DefaultRedirPort   = 7892
	DefaultSocksPort   = 1080
	DefaultRoutingMark = 0x55
)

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
	RedirPort   int          `yaml:"redir-port,omitempty"`
	SocksPort   int          `yaml:"socks-port,omitempty"`
	RoutingMark int          `yaml:"routing-mark,omitempty"`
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

	port := opt.InboundPort
	switch f.Role {
	case rules.RoleEgress:
		if port == 0 {
			port = DefaultRedirPort
		}
		cfg.RedirPort = port
		mark := opt.RoutingMark
		if mark == 0 {
			mark = DefaultRoutingMark
		}
		cfg.RoutingMark = mark
	case rules.RoleIngress:
		if port == 0 {
			port = DefaultSocksPort
		}
		cfg.SocksPort = port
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
		cfg.Rules = append(cfg.Rules, fmt.Sprintf("%s,%s,%s", ruleType(r.Match), r.Value, target(r.Outbound)))
	}
	cfg.Rules = append(cfg.Rules, "MATCH,"+target(f.Default))

	return yaml.Marshal(cfg)
}

func ruleType(m rules.MatchType) string {
	if m == rules.MatchDomain {
		return "DOMAIN"
	}
	return "DOMAIN-SUFFIX"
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
