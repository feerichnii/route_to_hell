package rules

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateRejectsWrongOutboundForRole(t *testing.T) {
	f := Seed(RoleIngress)
	f.Rules = append(f.Rules, Rule{Match: MatchDomainSuffix, Value: "chatgpt.com", Outbound: OutIPRoyal})
	if err := Validate(f); err == nil {
		t.Fatal("ingress не должен иметь outbound iproyal")
	}
}

func TestValidateNormalizesAndRejectsDuplicates(t *testing.T) {
	f := Seed(RoleEgress)
	f.Rules = []Rule{
		{Match: MatchDomainSuffix, Value: " ChatGPT.com. ", Outbound: OutIPRoyal},
		{Match: MatchDomainSuffix, Value: "chatgpt.com", Outbound: OutIPRoyal},
	}
	if err := Validate(f); err == nil {
		t.Fatal("ожидался дубликат после нормализации")
	}
	if got := f.Rules[0].Value; got != "chatgpt.com" {
		t.Fatalf("нормализация: %q", got)
	}
}

func TestValidateRejectsBadValue(t *testing.T) {
	f := Seed(RoleEgress)
	f.Rules = []Rule{{Match: MatchDomain, Value: "bad host", Outbound: OutDirect}}
	if err := Validate(f); err == nil {
		t.Fatal("ожидалась ошибка значения с пробелом")
	}
}

func TestLoadSeedsWhenMissingAndRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.yaml")
	f, err := Load(path, RoleEgress)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rules) == 0 {
		t.Fatal("seed пустой")
	}
	f.Rules = append(f.Rules, Rule{Match: MatchDomain, Value: "example.org", Outbound: OutDirect})
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	again, err := Load(path, RoleEgress)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Rules) != len(f.Rules) {
		t.Fatalf("после round-trip %d правил, want %d", len(again.Rules), len(f.Rules))
	}
}

func TestLoadRejectsRoleMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.yaml")
	if err := Save(path, Seed(RoleEgress)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, RoleIngress); err == nil {
		t.Fatal("ожидалась ошибка роли")
	}
}

func TestNormalizeStripsWildcardAndLeadingDot(t *testing.T) {
	for in, want := range map[string]string{
		".ru":           "ru",
		"*.ru":          "ru",
		" *.Yandex.RU.": "yandex.ru",
		"..ru":          "ru",
	} {
		if got := NormalizeValue(in); got != want {
			t.Errorf("NormalizeValue(%q) = %q, want %q", in, got, want)
		}
	}
}

// Значение попадает в строку правила mihomo через запятую — запятая и прочее
// не должны пройти, иначе можно дописать в правило свою цель/параметры.
func TestValidateRejectsInjection(t *testing.T) {
	for _, v := range []string{
		"evil.com,REJECT",
		"evil.com,iproyal",
		"a.com\nMATCH,DIRECT",
		"a..com",
		"-a.com",
		"a-.com",
		"пример.рф",
		"a.com#x",
		"a com",
		"host:443",
		"a/b",
		strings.Repeat("a", 64) + ".com",
	} {
		f := Seed(RoleEgress)
		f.Rules = []Rule{{Match: MatchDomainSuffix, Value: v, Outbound: OutDirect}}
		if err := Validate(f); err == nil {
			t.Errorf("значение %q должно быть отклонено", v)
		}
	}
}

func TestValidateAcceptsRealDomains(t *testing.T) {
	for _, v := range []string{"ru", "chatgpt.com", "xn--e1afmkfd.xn--p1ai", "_dmarc.example.org", "a-b.c0.io"} {
		f := Seed(RoleEgress)
		f.Rules = []Rule{{Match: MatchDomainSuffix, Value: v, Outbound: OutDirect}}
		if err := Validate(f); err != nil {
			t.Errorf("значение %q должно проходить: %v", v, err)
		}
	}
}
