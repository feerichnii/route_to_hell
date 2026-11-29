// Package rules хранит правила маршрутизации «что → куда» и проверяет их.
package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Role string

const (
	RoleIngress Role = "ingress"
	RoleEgress  Role = "egress"
)

type MatchType string

const (
	MatchDomain       MatchType = "domain"
	MatchDomainSuffix MatchType = "domain_suffix"
	MatchIPCIDR       MatchType = "ip_cidr" // IPv4 или IPv6, например 203.0.113.0/24
)

// MatchTypes — все типы правил в порядке показа в UI.
var MatchTypes = []MatchType{MatchDomainSuffix, MatchDomain, MatchIPCIDR}

// Outbound — куда уходит трафик. Набор зависит от роли.
const (
	OutDirect = "direct" // в интернет с этого узла
	OutProxy  = "proxy"  // egress: HTTP-прокси из PROXY_URL (CONNECT по имени хоста)
	OutEgress = "egress" // ingress: дальше на egress (SOCKS5 через ssh -L)
)

var allowedOutbounds = map[Role][]string{
	RoleIngress: {OutDirect, OutEgress},
	RoleEgress:  {OutDirect, OutProxy},
}

var defaultOutbound = map[Role]string{
	RoleIngress: OutEgress,
	RoleEgress:  OutDirect,
}

type Rule struct {
	Match    MatchType `yaml:"match" json:"match"`
	Value    string    `yaml:"value" json:"value"`
	Outbound string    `yaml:"outbound" json:"outbound"`
}

type File struct {
	Role    Role   `yaml:"role" json:"role"`
	Default string `yaml:"default" json:"default"`
	Rules   []Rule `yaml:"rules" json:"rules"`
}

// Outbounds возвращает допустимые outbound для роли.
func Outbounds(role Role) []string {
	return allowedOutbounds[role]
}

// Seed возвращает пустой набор: куда что направлять, решает оператор в UI.
func Seed(role Role) *File {
	return &File{Role: role, Default: defaultOutbound[role], Rules: []Rule{}}
}

// NormalizeValue приводит домен к виду без пробелов, в нижнем регистре,
// без точки на конце и без ведущих «*.» / «.»: mihomo ждёт в DOMAIN-SUFFIX
// просто «ru», а не «.ru» или «*.ru».
func NormalizeValue(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimSuffix(v, ".")
	v = strings.TrimPrefix(v, "*.")
	v = strings.TrimLeft(v, ".")
	return v
}

// NormalizeCIDR приводит CIDR к каноническому виду сети: «10.1.2.3/8» → «10.0.0.0/8».
// Голый IP без маски считается одиночным адресом (/32 или /128).
func NormalizeCIDR(v string) (string, error) {
	v = strings.TrimSpace(v)
	if !strings.Contains(v, "/") {
		ip, err := netip.ParseAddr(v)
		if err != nil {
			return "", fmt.Errorf("ожидается CIDR вида 1.2.3.0/24")
		}
		return netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()).String(), nil
	}
	pfx, err := netip.ParsePrefix(v)
	if err != nil {
		return "", fmt.Errorf("ожидается CIDR вида 1.2.3.0/24")
	}
	if pfx.Addr().Zone() != "" {
		return "", fmt.Errorf("зона IPv6 недопустима")
	}
	return pfx.Masked().String(), nil
}

// ValidateDomain проверяет, что v — имя хоста (или суффикс) из ASCII-меток.
// Значение подставляется в строку правила mihomo через запятую, поэтому
// разрешено только [a-z0-9_-] и точки: ни запятых, ни пробелов, ни прочего.
// Кириллические домены нужно вводить в punycode (xn--...).
func ValidateDomain(v string) error {
	if v == "" {
		return errors.New("пустое значение")
	}
	if len(v) > 253 {
		return errors.New("длиннее 253 символов")
	}
	for _, label := range strings.Split(v, ".") {
		if label == "" {
			return errors.New("пустая метка (две точки подряд)")
		}
		if len(label) > 63 {
			return fmt.Errorf("метка %q длиннее 63 символов", label)
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("метка %q начинается или кончается дефисом", label)
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			switch {
			case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
			case c >= 0x80:
				return errors.New("не-ASCII символы: введите домен в punycode (xn--...)")
			default:
				return fmt.Errorf("недопустимый символ %q", c)
			}
		}
	}
	return nil
}

// Validate проверяет файл целиком. Возвращает первую найденную ошибку.
func Validate(f *File) error {
	if f == nil {
		return errors.New("пустой файл правил")
	}
	if _, ok := allowedOutbounds[f.Role]; !ok {
		return fmt.Errorf("неизвестная роль %q", f.Role)
	}
	if !contains(allowedOutbounds[f.Role], f.Default) {
		return fmt.Errorf("default %q недопустим для роли %s", f.Default, f.Role)
	}
	seen := map[string]bool{}
	for i := range f.Rules {
		r := &f.Rules[i]
		switch r.Match {
		case MatchDomain, MatchDomainSuffix:
			r.Value = NormalizeValue(r.Value)
			if err := ValidateDomain(r.Value); err != nil {
				return fmt.Errorf("правило %d: некорректное значение %q: %w", i+1, r.Value, err)
			}
		case MatchIPCIDR:
			v, err := NormalizeCIDR(r.Value)
			if err != nil {
				return fmt.Errorf("правило %d: некорректный CIDR %q: %w", i+1, r.Value, err)
			}
			r.Value = v
		default:
			return fmt.Errorf("правило %d: неизвестный match %q", i+1, r.Match)
		}
		if !contains(allowedOutbounds[f.Role], r.Outbound) {
			return fmt.Errorf("правило %d: outbound %q недопустим для роли %s", i+1, r.Outbound, f.Role)
		}
		key := string(r.Match) + "|" + r.Value
		if seen[key] {
			return fmt.Errorf("правило %d: дубликат %s %s", i+1, r.Match, r.Value)
		}
		seen[key] = true
	}
	return nil
}

// Load читает YAML. Если файла нет — создаёт стартовый набор для роли и сохраняет его.
func Load(path string, role Role) (*File, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		f := Seed(role)
		if err := Save(path, f); err != nil {
			return nil, err
		}
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("разбор %s: %w", path, err)
	}
	if f.Role != role {
		return nil, fmt.Errorf("в файле роль %q, а приложение запущено как %q", f.Role, role)
	}
	if err := Validate(&f); err != nil {
		return nil, err
	}
	return &f, nil
}

// Read читает и проверяет файл правил, ничего не создавая.
// Если файла нет, ошибка удовлетворяет errors.Is(err, os.ErrNotExist).
func Read(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("разбор %s: %w", path, err)
	}
	if f.Rules == nil {
		f.Rules = []Rule{}
	}
	if err := Validate(&f); err != nil {
		return nil, err
	}
	return &f, nil
}

// Revision — sha256 канонического YAML проверенного файла правил.
// Меняется при любом изменении роли, default или списка правил.
func Revision(f *File) (string, error) {
	if err := Validate(f); err != nil {
		return "", err
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Save атомарно пишет файл (через временный файл и rename).
func Save(path string, f *File) error {
	if err := Validate(f); err != nil {
		return err
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rules-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
