package cli

import (
	"errors"
	"os"

	"github.com/feerichnii/route_to_hell/internal/apperr"
	"github.com/feerichnii/route_to_hell/internal/rules"
)

type rulesShowResult struct {
	Revision string       `json:"revision"`
	Role     rules.Role   `json:"role"`
	Default  string       `json:"default"`
	Rules    []rules.Rule `json:"rules"`
}

// detectRole берёт роль из rules.yaml; пусто, если узел не установлен.
func detectRole(ctx *Context) rules.Role {
	f, err := rules.Read(ctx.Paths.Rules())
	if err != nil {
		return ""
	}
	return f.Role
}

func readRules(ctx *Context) (*rules.File, error) {
	f, err := rules.Read(ctx.Paths.Rules())
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, apperr.Newf(apperr.NotInstalled, "нет %s: узел не установлен", ctx.show(ctx.Paths.Rules()))
	case err != nil:
		return nil, apperr.Wrap(apperr.Validation, "rules.yaml не проходит проверку", err)
	}
	return f, nil
}

func cmdRulesShow(ctx *Context, args []string) (any, error) {
	if len(args) != 0 {
		return nil, usageError{"rules show не принимает аргументов"}
	}
	f, err := readRules(ctx)
	if err != nil {
		return nil, err
	}
	rev, err := rules.Revision(f)
	if err != nil {
		return nil, apperr.From(err)
	}
	return rulesShowResult{Revision: rev, Role: f.Role, Default: f.Default, Rules: f.Rules}, nil
}
