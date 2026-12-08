package main

import (
	"context"

	"github.com/amaldevice/sasmita/internal/desktop"
)

// Skill commands. Every call crosses desktop.Bindings; the shell owns no skill
// state of its own (ticket #179). Declared here so the generated TypeScript
// client exposes the "/" picker, drawer and settings commands.
func (s *shellService) ListSkills(ctx context.Context) (desktop.SkillListDTO, error) {
	return s.bindings.ListSkills(ctx)
}

func (s *shellService) GetSkill(ctx context.Context, name string) (desktop.SkillDetailDTO, error) {
	return s.bindings.GetSkill(ctx, name)
}

func (s *shellService) SaveSkill(ctx context.Context, name, content string) (desktop.SkillDetailDTO, error) {
	return s.bindings.SaveSkill(ctx, name, content)
}

func (s *shellService) DeleteSkill(ctx context.Context, name string) error {
	return s.bindings.DeleteSkill(ctx, name)
}

func (s *shellService) GetSkillSettings(ctx context.Context) (desktop.SkillSettingsDTO, error) {
	return s.bindings.GetSkillSettings(ctx)
}

func (s *shellService) SetSkillsIncludeGlobalAgents(ctx context.Context, include bool) error {
	return s.bindings.SetSkillsIncludeGlobalAgents(ctx, include)
}

func (s *shellService) TrustSkillRoot(ctx context.Context, root string) error {
	return s.bindings.TrustSkillRoot(ctx, root)
}

func (s *shellService) UntrustSkillRoot(ctx context.Context, root string) error {
	return s.bindings.UntrustSkillRoot(ctx, root)
}
