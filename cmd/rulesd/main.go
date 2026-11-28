// rulesd — UI и API правил маршрутизации для ingress/egress.
package main

import (
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/feerichnii/route_to_hell/internal/render"
	"github.com/feerichnii/route_to_hell/internal/rules"
	"github.com/feerichnii/route_to_hell/internal/web"
)

func main() {
	role := flag.String("role", envOr("SELFVPN_ROLE", "egress"), "ingress | egress")
	listen := flag.String("listen", envOr("RULESD_LISTEN", "127.0.0.1:8080"), "адрес UI (только loopback без RULESD_ALLOW_REMOTE=1)")
	rulesPath := flag.String("rules", envOr("RULESD_RULES", "/etc/selfvpn/rules.yaml"), "путь к YAML с правилами")
	outPath := flag.String("out", envOr("RULESD_OUT", "/etc/selfvpn/mihomo.yaml"), "куда писать конфиг mihomo")
	core := flag.String("core", envOr("RULESD_CORE", ""), "путь к mihomo (для проверки -t)")
	reload := flag.String("reload", envOr("RULESD_RELOAD_CMD", ""), "команда после успешного apply, например systemctl restart selfvpn-mihomo")
	socksPort := flag.Int("socks-port", envInt("RULESD_SOCKS_PORT", 1080), "SOCKS5-вход mihomo на 127.0.0.1 (сюда приходит ssh -L)")
	egressSocks := flag.String("egress-socks", envOr("RULESD_EGRESS_SOCKS", "127.0.0.1:16154"), "ingress: SOCKS5 egress (локальный конец ssh -L до mihomo на egress)")
	flag.Parse()

	cfg := web.Config{
		Role:        rules.Role(*role),
		Listen:      *listen,
		RulesPath:   *rulesPath,
		OutPath:     *outPath,
		CoreBin:     *core,
		ReloadCmd:   *reload,
		EgressSocks: *egressSocks,
		SocksPort:   *socksPort,
		IPRoyal:     iproyalFromEnv(),
	}
	if v := os.Getenv("RULESD_ALLOWED_HOSTS"); v != "" {
		cfg.AllowedHosts = strings.Split(v, ",")
	}

	srv, err := web.New(cfg)
	if err != nil {
		log.Fatalf("rulesd: %v", err)
	}
	log.Printf("rulesd role=%s listen=%s rules=%s out=%s", cfg.Role, cfg.Listen, cfg.RulesPath, cfg.OutPath)
	hs := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := hs.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

// iproyalFromEnv читает IPROYAL_URL или SOCKS5_URL (формат как в /etc/selfvpn/env).
// Пароль в лог не выводится.
func iproyalFromEnv() *render.Proxy {
	raw := os.Getenv("IPROYAL_URL")
	if raw == "" {
		raw = os.Getenv("SOCKS5_URL")
	}
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		log.Printf("rulesd: IPROYAL_URL/SOCKS5_URL не разобран")
		return nil
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		log.Printf("rulesd: порт IPRoyal не разобран")
		return nil
	}
	pass, _ := u.User.Password()
	return &render.Proxy{
		Host:     u.Hostname(),
		Port:     port,
		Username: u.User.Username(),
		Password: pass,
	}
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		log.Printf("rulesd: %s=%q не число, беру %d", k, v, def)
	}
	return def
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
