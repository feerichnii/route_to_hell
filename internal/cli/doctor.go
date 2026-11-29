package cli

import (
	"fmt"
	"os"
)

type check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok | warn | err
	Detail string `json:"detail,omitempty"`
}

type doctorResult struct {
	OK     bool    `json:"ok"`
	Checks []check `json:"checks"`
}

func cmdDoctor(ctx *Context, _ []string) (any, error) {
	var cs []check
	add := func(name, status, detail string) { cs = append(cs, check{name, status, detail}) }

	if ctx.Env.euid() == 0 {
		add("root", "ok", "rulesd запущен от root")
	} else {
		add("root", "warn", "rulesd запущен не от root; install/apply потребуют sudo")
	}

	fi, err := os.Stat(ctx.Paths.Etc())
	switch {
	case err != nil:
		add("каталог "+ctx.show(ctx.Paths.Etc()), "err", "нет каталога: узел не установлен")
	case fi.Mode().Perm()&0o007 != 0:
		add("каталог "+ctx.show(ctx.Paths.Etc()), "err", fmt.Sprintf("права %04o: доступно всем, нужно 0750", fi.Mode().Perm()))
	default:
		add("каталог "+ctx.show(ctx.Paths.Etc()), "ok", fmt.Sprintf("права %04o", fi.Mode().Perm()))
	}

	if f, err := rulesCheck(ctx); err != nil {
		add("rules.yaml", "err", err.Error())
	} else {
		add("rules.yaml", "ok", f)
	}

	res := doctorResult{OK: true, Checks: cs}
	for _, c := range cs {
		if c.Status == "err" {
			res.OK = false
		}
	}
	return res, nil
}

func rulesCheck(ctx *Context) (string, error) {
	f, err := readRules(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("роль %s, правил: %d", f.Role, len(f.Rules)), nil
}
