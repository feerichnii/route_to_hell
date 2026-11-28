// Package web — HTTP-сервер дашборда и правил (HTMX + html/template).
package web

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/feerichnii/route_to_hell/internal/render"
	"github.com/feerichnii/route_to_hell/internal/rules"
)

//go:embed templates/index.html
var templateFS embed.FS

// Config — настройки сервера.
type Config struct {
	Role        rules.Role
	Listen      string        // по умолчанию 127.0.0.1:8080
	RulesPath   string        // YAML с правилами
	OutPath     string        // куда пишем конфиг mihomo (YAML)
	CoreBin     string        // опционально: mihomo, для `mihomo -t`
	ReloadCmd   string        // опционально: вызывается после успешного Apply
	IPRoyal     *render.Proxy // egress
	EgressSocks string        // ingress: host:port egress SOCKS5
}

type check struct {
	Name   string
	Status string // ok | warn | err
	Detail string
}

type ruleRow struct {
	Index    int
	Match    string
	Value    string
	Outbound string
}

type pageData struct {
	Role        string
	Listen      string
	RulesPath   string
	OutPath     string
	Default     string
	Outbounds   []string
	MatchTypes  []string
	Rules       []ruleRow
	Checks      []check
	Flash       string
	FlashError  bool
	LastApply   string
	RulesCount  int
	IPRoyalHost string
}

// Server держит состояние на один процесс (один пользователь).
type Server struct {
	cfg       Config
	mu        sync.Mutex
	tmpl      *template.Template
	lastApply time.Time
	flash     string
	flashErr  bool
}

// New создаёт сервер и проверяет конфиг на старте.
func New(cfg Config) (*Server, error) {
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8080"
	}
	if err := requireLoopback(cfg.Listen); err != nil {
		return nil, err
	}
	t, err := template.ParseFS(templateFS, "templates/index.html")
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, tmpl: t}
	if fi, err := os.Stat(cfg.OutPath); err == nil {
		s.lastApply = fi.ModTime()
	}
	return s, nil
}

// Handler возвращает маршруты.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("POST /rules/add", s.handleAdd)
	mux.HandleFunc("POST /rules/delete", s.handleDelete)
	mux.HandleFunc("POST /rules/default", s.handleDefault)
	mux.HandleFunc("POST /apply", s.handleApply)
	return mux
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.render(w, s.buildPage())
}

func (s *Server) handleAdd(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := rules.Load(s.cfg.RulesPath, s.cfg.Role)
	if err != nil {
		s.setFlash(err.Error(), true)
		s.redirect(w, r)
		return
	}
	match := rules.MatchType(r.FormValue("match"))
	value := r.FormValue("value")
	outbound := r.FormValue("outbound")
	f.Rules = append(f.Rules, rules.Rule{Match: match, Value: value, Outbound: outbound})
	if err := rules.Save(s.cfg.RulesPath, f); err != nil {
		s.setFlash(err.Error(), true)
	} else {
		s.setFlash("Правило добавлено. Нажми «Применить», чтобы записать конфиг.", false)
	}
	s.redirect(w, r)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := rules.Load(s.cfg.RulesPath, s.cfg.Role)
	if err != nil {
		s.setFlash(err.Error(), true)
		s.redirect(w, r)
		return
	}
	idx, err := strconv.Atoi(r.FormValue("index"))
	if err != nil || idx < 0 || idx >= len(f.Rules) {
		s.setFlash("Неверный номер правила", true)
		s.redirect(w, r)
		return
	}
	f.Rules = append(f.Rules[:idx], f.Rules[idx+1:]...)
	if err := rules.Save(s.cfg.RulesPath, f); err != nil {
		s.setFlash(err.Error(), true)
	} else {
		s.setFlash("Правило удалено. Нажми «Применить».", false)
	}
	s.redirect(w, r)
}

func (s *Server) handleDefault(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := rules.Load(s.cfg.RulesPath, s.cfg.Role)
	if err != nil {
		s.setFlash(err.Error(), true)
		s.redirect(w, r)
		return
	}
	f.Default = r.FormValue("default")
	if err := rules.Save(s.cfg.RulesPath, f); err != nil {
		s.setFlash(err.Error(), true)
	} else {
		s.setFlash("Выход по умолчанию изменён. Нажми «Применить».", false)
	}
	s.redirect(w, r)
}

// handleApply: рендер → проверка mihomo -t → атомарная замена → reload.
// Если проверка или reload падают, прежний конфиг остаётся/возвращается.
func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.apply(); err != nil {
		s.setFlash(err.Error(), true)
	} else {
		s.setFlash("Конфиг применён.", false)
		s.lastApply = time.Now()
	}
	s.redirect(w, r)
}

func (s *Server) apply() error {
	f, err := rules.Load(s.cfg.RulesPath, s.cfg.Role)
	if err != nil {
		return err
	}
	cfgJSON, err := render.Render(f, render.Options{IPRoyal: s.cfg.IPRoyal, EgressSocks: s.cfg.EgressSocks})
	if err != nil {
		return err
	}

	dir := filepath.Dir(s.cfg.OutPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mihomo-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(cfgJSON); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if s.cfg.CoreBin != "" {
		if out, err := s.coreCheck(tmp.Name()); err != nil {
			return fmt.Errorf("mihomo -t не прошёл, конфиг не заменён: %s", tail(out))
		}
	}

	prev, prevErr := os.ReadFile(s.cfg.OutPath)
	if err := os.Rename(tmp.Name(), s.cfg.OutPath); err != nil {
		return err
	}

	if s.cfg.ReloadCmd != "" {
		if out, err := exec.Command("sh", "-c", s.cfg.ReloadCmd).CombinedOutput(); err != nil {
			// rollback: вернуть прежний конфиг
			if prevErr == nil {
				_ = os.WriteFile(s.cfg.OutPath, prev, 0o600)
			} else {
				_ = os.Remove(s.cfg.OutPath)
			}
			return fmt.Errorf("reload упал, конфиг откатан: %s", tail(out))
		}
	}
	return nil
}

func (s *Server) buildPage() pageData {
	p := pageData{
		Role:       string(s.cfg.Role),
		Listen:     s.cfg.Listen,
		RulesPath:  s.cfg.RulesPath,
		OutPath:    s.cfg.OutPath,
		Outbounds:  rules.Outbounds(s.cfg.Role),
		MatchTypes: []string{string(rules.MatchDomainSuffix), string(rules.MatchDomain)},
		Flash:      s.flash,
		FlashError: s.flashErr,
		LastApply:  "никогда",
	}
	if s.cfg.IPRoyal != nil {
		p.IPRoyalHost = fmt.Sprintf("%s:%d", s.cfg.IPRoyal.Host, s.cfg.IPRoyal.Port)
	}
	if !s.lastApply.IsZero() {
		p.LastApply = s.lastApply.Format("2006-01-02 15:04:05")
	}
	s.flash, s.flashErr = "", false

	f, err := rules.Load(s.cfg.RulesPath, s.cfg.Role)
	if err != nil {
		p.Checks = append(p.Checks, check{"Файл правил", "err", err.Error()})
		return p
	}
	p.Default = f.Default
	p.RulesCount = len(f.Rules)
	for i, rl := range f.Rules {
		p.Rules = append(p.Rules, ruleRow{Index: i, Match: string(rl.Match), Value: rl.Value, Outbound: rl.Outbound})
	}
	p.Checks = append(p.Checks, check{"Файл правил", "ok", fmt.Sprintf("%d правил, роль %s", len(f.Rules), f.Role)})

	needsProxy := needsOutbound(f, rules.OutIPRoyal)
	switch {
	case needsProxy && s.cfg.IPRoyal == nil:
		p.Checks = append(p.Checks, check{"IPRoyal", "err", "правила используют iproyal, но SOCKS5_URL/IPROYAL_URL не задан"})
	case s.cfg.IPRoyal != nil:
		p.Checks = append(p.Checks, check{"IPRoyal", "ok", fmt.Sprintf("%s:%d (пароль скрыт)", s.cfg.IPRoyal.Host, s.cfg.IPRoyal.Port)})
	default:
		p.Checks = append(p.Checks, check{"IPRoyal", "warn", "не используется в этой роли"})
	}

	if cfgYAML, err := render.Render(f, render.Options{IPRoyal: s.cfg.IPRoyal, EgressSocks: s.cfg.EgressSocks}); err != nil {
		p.Checks = append(p.Checks, check{"Рендер mihomo", "err", err.Error()})
	} else {
		p.Checks = append(p.Checks, check{"Рендер mihomo", "ok", fmt.Sprintf("%d байт (в памяти)", len(cfgYAML))})
	}

	switch {
	case s.cfg.CoreBin == "":
		p.Checks = append(p.Checks, check{"mihomo -t", "warn", "бинарь не задан (-core)"})
	default:
		if _, err := os.Stat(s.cfg.OutPath); err != nil {
			p.Checks = append(p.Checks, check{"mihomo -t", "warn", "конфиг ещё не записан, нажми «Применить»"})
		} else if out, err := s.coreCheck(s.cfg.OutPath); err != nil {
			p.Checks = append(p.Checks, check{"mihomo -t", "err", tail(out)})
		} else {
			p.Checks = append(p.Checks, check{"mihomo -t", "ok", "текущий конфиг валиден"})
		}
	}

	if s.cfg.ReloadCmd == "" {
		p.Checks = append(p.Checks, check{"Reload", "warn", "команда не задана — конфиг пишется, процесс не перезапускается"})
	} else {
		p.Checks = append(p.Checks, check{"Reload", "ok", "после Apply: " + s.cfg.ReloadCmd})
	}
	return p
}

// coreCheck запускает `mihomo -t` в каталоге конфига (там же mihomo держит свои данные).
func (s *Server) coreCheck(cfgPath string) ([]byte, error) {
	return exec.Command(s.cfg.CoreBin, "-t", "-d", filepath.Dir(cfgPath), "-f", cfgPath).CombinedOutput()
}

func (s *Server) render(w http.ResponseWriter, p pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var buf bytes.Buffer
	if err := s.tmpl.Execute(&buf, p); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) setFlash(msg string, isErr bool) {
	s.flash, s.flashErr = msg, isErr
}

func needsOutbound(f *rules.File, out string) bool {
	if f.Default == out {
		return true
	}
	for _, r := range f.Rules {
		if r.Outbound == out {
			return true
		}
	}
	return false
}

func requireLoopback(listen string) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("listen %q: %w", listen, err)
	}
	ip := net.ParseIP(host)
	if host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return nil
	}
	if os.Getenv("RULESD_ALLOW_REMOTE") == "1" {
		return nil
	}
	return errors.New("listen не на loopback; для внешнего адреса задай RULESD_ALLOW_REMOTE=1 (без auth — не делать)")
}

func tail(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 800 {
		s = "..." + s[len(s)-800:]
	}
	return s
}
