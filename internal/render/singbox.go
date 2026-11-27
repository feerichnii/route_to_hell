// Package render превращает правила в конфиг sing-box.
package render

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"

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
	IPRoyal     *Proxy // egress: outbound iproyal
	EgressSocks string // ingress: адрес SOCKS5 egress, например 127.0.0.1:16154
}

type outbound map[string]any
type routeRule map[string]any

// Render строит sing-box JSON из правил.
func Render(f *rules.File, opt Options) ([]byte, error) {
	if err := rules.Validate(f); err != nil {
		return nil, err
	}

	var outs []outbound
	outs = append(outs, outbound{"type": "direct", "tag": rules.OutDirect})

	needed := map[string]bool{}
	for _, r := range f.Rules {
		needed[r.Outbound] = true
	}
	needed[f.Default] = true

	if needed[rules.OutIPRoyal] {
		if opt.IPRoyal == nil {
			return nil, fmt.Errorf("правила используют %s, но прокси не задан", rules.OutIPRoyal)
		}
		outs = append(outs, outbound{
			"type":        "http",
			"tag":         rules.OutIPRoyal,
			"server":      opt.IPRoyal.Host,
			"server_port": opt.IPRoyal.Port,
			"username":    opt.IPRoyal.Username,
			"password":    opt.IPRoyal.Password,
		})
	}

	if needed[rules.OutEgress] {
		host, port, err := splitHostPort(opt.EgressSocks)
		if err != nil {
			return nil, fmt.Errorf("правила используют %s, но адрес egress задан неверно: %w", rules.OutEgress, err)
		}
		outs = append(outs, outbound{
			"type":        "socks",
			"tag":         rules.OutEgress,
			"version":     "5",
			"server":      host,
			"server_port": port,
		})
	}

	var rr []routeRule
	for _, r := range f.Rules {
		rr = append(rr, routeRule{string(r.Match): []string{r.Value}, "outbound": r.Outbound})
	}

	cfg := map[string]any{
		"log":       map[string]any{"level": "info"},
		"outbounds": outs,
		"route": map[string]any{
			"rules": rr,
			"final": f.Default,
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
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
