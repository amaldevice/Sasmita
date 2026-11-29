package modes

import (
	"context"
	"errors"
)

// UserListFunc loads persisted user Modes. The seam is a function so the modes
// package does not depend on SQL, appsvc or any shell (GLOSSARY "Mode").
type UserListFunc func(context.Context) ([]Mode, error)

// Resolver overlays user Modes on the read-only built-in catalog. Built-ins
// always win: a persisted record may never shadow one.
type Resolver struct {
	list UserListFunc
}

func NewResolver(list UserListFunc) *Resolver { return &Resolver{list: list} }

func cloneMode(mode Mode) Mode {
	mode.ToolsetIDs = append([]string(nil), mode.ToolsetIDs...)
	mode.SkillIDs = append([]string(nil), mode.SkillIDs...)
	return mode
}

func isBuiltInID(id string) bool {
	for _, builtin := range builtins {
		if builtin.ID == id {
			return true
		}
	}
	return false
}

func (r *Resolver) userModes(ctx context.Context) ([]Mode, error) {
	if r == nil || r.list == nil {
		return nil, nil
	}
	all, err := r.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Mode, 0, len(all))
	for _, mode := range all {
		if isBuiltInID(mode.ID) {
			continue
		}
		mode.BuiltIn = false
		mode.Available = true
		out = append(out, cloneMode(mode))
	}
	return out, nil
}

// List returns built-ins first, then user Modes, so the Mode chip is stable on
// every turn. A failing user store degrades to the built-in catalog.
func (r *Resolver) List(ctx context.Context) []Mode {
	out := List()
	users, err := r.userModes(ctx)
	if err != nil {
		return out
	}
	return append(out, users...)
}

// Select resolves an ID (empty means Chat), consulting built-ins before user
// Modes. Unlike List, a failed user store fails closed.
func (r *Resolver) Select(ctx context.Context, id string) (Mode, error) {
	if id == "" {
		id = ModeChat
	}
	if builtin, err := Select(id); err == nil {
		return builtin, nil
	} else if !errors.Is(err, ErrUnknownMode) {
		return Mode{}, err
	}
	users, err := r.userModes(ctx)
	if err != nil {
		return Mode{}, err
	}
	for _, mode := range users {
		if mode.ID == id {
			if !mode.Available {
				return Mode{}, ErrModeUnavailable
			}
			return cloneMode(mode), nil
		}
	}
	return Mode{}, ErrUnknownMode
}
