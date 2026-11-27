package rules

import (
	"path/filepath"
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
