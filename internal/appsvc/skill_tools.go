package appsvc

import (
	"context"
	"fmt"
	"strings"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/skills"
	"github.com/amaldevice/sasmita/internal/tools"
)

var _ tools.SkillLookup = (*skillLookupSeam)(nil)

// skillLookupSeam bridges the service skill index to the tool seam. The
// registry holds this pointer before the Service exists; New sets svc before
// returning, and tools only call it at Execute time.
type skillLookupSeam struct {
	svc *Service
}

// GetSkill resolves one skill by name with the same trust gate, collision
// priority and project isolation as the context-note path. Unknown or
// project-invisible names fail closed with ErrNotFound so callers cannot
// distinguish them.
func (l *skillLookupSeam) GetSkill(ctx context.Context, projectID, name string) (skills.Entry, error) {
	if l == nil || l.svc == nil {
		return skills.Entry{}, fmt.Errorf("%w: skill index is not configured", domain.ErrInvalidArgument)
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return skills.Entry{}, fmt.Errorf("%w: skill name is required", domain.ErrInvalidArgument)
	}
	entry, err := l.svc.GetSkill(ctx, trimmed)
	if err != nil {
		return skills.Entry{}, err
	}
	var root string
	if strings.TrimSpace(projectID) != "" {
		if p, err := l.svc.store.GetProject(ctx, projectID); err == nil {
			root = projectRoot(p.RootURI)
		} else {
			return skills.Entry{}, fmt.Errorf("%w: skill %q", domain.ErrNotFound, trimmed)
		}
	}
	if !l.svc.skillVisible(entry, root) {
		return skills.Entry{}, fmt.Errorf("%w: skill %q", domain.ErrNotFound, trimmed)
	}
	return entry, nil
}
