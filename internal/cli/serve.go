package cli

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/feerichnii/route_to_hell/internal/render"
	"github.com/feerichnii/route_to_hell/internal/rules"
	"github.com/feerichnii/route_to_hell/internal/web"
)

// runServe — прежний веб-интерфейс; уходит вместе с пакетом web, когда редактор переедет в приложение.
func runServe(ctx *Context, args []string) int {
	env := ctx.Env
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	role := fs.String("role", envOr(env, "SELFVPN_ROLE", "egress"), "ingress | egress")
	listen := fs.String("listen", envOr(env, "RULESD_LISTEN", "127.0.0.1:8080"), "адрес UI (только loopback без RULESD_ALLOW_REMOTE=1)")
	rulesPath := fs.String("rules", envOr(env, "RULESD_RULES", ctx.Paths.Rules()), "путь к YAML с правилами")
	outPath := fs.String("out", envOr(env, "RULESD_OUT", ctx.Paths.Mihomo()), "куда писать конфиг mihomo")
	core := fs.String("core", envOr(env, "RULESD_CORE", ""), "путь к mihomo (для проверки -t)")
	reload := fs.String("reload", envOr(env, "RULESD_RELOAD_CMD", ""), "команда после успешного apply, например systemctl restart selfvpn-mihomo")
	socksPort := fs.Int("socks-port", envInt(env, "RULESD_SOCKS_PORT", 1080), "SOCKS5-вход mihomo на 127.0.0.1 (сюда приходит ssh -L)")
	egressSocks := fs.String("egress-socks", envOr(env, "RULESD_EGRESS_SOCKS", "127.0.0.1:16154"), "ingress: SOCKS5 egress (локальный конец ssh -L до mihomo на egress)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	cfg := web.Config{
		Role:        rules.Role(*role),
		Listen:      *listen,
		RulesPath:   *rulesPath,
		OutPath:     *outPath,
		CoreBin:     *core,
		ReloadCmd:   *reload,
		EgressSocks: *egressSocks,
		SocksPort:   *socksPort,
		Proxy:       proxyFromEnv(env),
	}
	if v := env.getenv("RULESD_ALLOWED_HOSTS"); v != "" {
		cfg.AllowedHosts = strings.Split(v, ",")
	}

	srv, err := web.New(cfg)
	if err != nil {
		fmt.Fprintf(env.Stderr, "rulesd: %v\n", err)
		return exitError
	}
	log.Printf("rulesd role=%s listen=%s rules=%s out=%s", cfg.Role, cfg.Listen, cfg.RulesPath, cfg.OutPath)
	hs := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := hs.ListenAndServe(); err != nil {
		fmt.Fprintf(env.Stderr, "rulesd: %v\n", err)
		return exitError
	}
	return exitOK
}

// proxyFromEnv читает PROXY_URL или SOCKS5_URL (scheme://user:pass@host:port).
// Пароль в лог не выводится.
func proxyFromEnv(env Env) *render.Proxy {
	raw := env.getenv("PROXY_URL")
	if raw == "" {
		raw = env.getenv("SOCKS5_URL")
	}
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		log.Printf("rulesd: PROXY_URL/SOCKS5_URL не разобран")
		return nil
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		log.Printf("rulesd: порт прокси не разобран")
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

func envInt(env Env, k string, def int) int {
	if v := env.getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		log.Printf("rulesd: %s=%q не число, беру %d", k, v, def)
	}
	return def
}

func envOr(env Env, k, def string) string {
	if v := env.getenv(k); v != "" {
		return v
	}
	return def
}
