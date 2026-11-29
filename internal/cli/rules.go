package cli

import (
	"errors"
	"os"

	"github.com/feerichnii/route_to_hell/internal/apperr"
	"github.com/feerichnii/route_to_hell/internal/node"
	"github.com/feerichnii/route_to_hell/internal/rules"
)

type rulesShowResult struct {
	Revision string       `json:"revision"`
	Role     rules.Role   `json:"role"`
	Default  string       `json:"default"`
	Rules    []rules.Rule `json:"rules"`
}

// loadNode читает node.yaml; его отсутствие означает, что узел не установлен.
func loadNode(ctx *Context) (*node.Node, error) {
	n, err := node.Read(ctx.Paths.Node())
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, apperr.Newf(apperr.NotInstalled, "нет %s: узел не установлен", ctx.show(ctx.Paths.Node()))
	case err != nil:
		return nil, apperr.Wrap(apperr.Validation, "node.yaml не проходит проверку", err)
	}
	return n, nil
}

// detectRole берёт роль из node.yaml; пусто, если узел не установлен.
func detectRole(ctx *Context) rules.Role {
	n, err := node.Read(ctx.Paths.Node())
	if err != nil {
		return ""
	}
	return n.Role
}

// readRules читает rules.yaml и проверяет его по выходам из node.yaml.
func readRules(ctx *Context, n *node.Node) (*rules.File, error) {
	f, err := rules.Read(ctx.Paths.Rules(), n.Names())
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, apperr.Newf(apperr.NotInstalled, "нет %s: узел не установлен", ctx.show(ctx.Paths.Rules()))
	case err != nil:
		return nil, apperr.Wrap(apperr.Validation, "rules.yaml не проходит проверку", err)
	}
	if f.Role != n.Role {
		return nil, apperr.Newf(apperr.Validation, "роль в rules.yaml (%s) не совпадает с node.yaml (%s)", f.Role, n.Role)
	}
	return f, nil
}

func cmdRulesShow(ctx *Context, args []string) (any, error) {
	if len(args) != 0 {
		return nil, usageError{"rules show не принимает аргументов"}
	}
	n, err := loadNode(ctx)
	if err != nil {
		return nil, err
	}
	f, err := readRules(ctx, n)
	if err != nil {
		return nil, err
	}
	rev, err := rules.Revision(f)
	if err != nil {
		return nil, apperr.From(err)
	}
	return rulesShowResult{Revision: rev, Role: f.Role, Default: f.Default, Rules: f.Rules}, nil
}
