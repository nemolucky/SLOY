package usecase

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	imagedomain "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
)

type galleryLocks struct {
	Images
	affected, retained []uuid.UUID
	calls              int
	err                error
}

func (g *galleryLocks) LockPublicAttachments(_ context.Context, affected, retained []uuid.UUID) error {
	g.calls++
	g.affected, g.retained = affected, retained
	return g.err
}

func TestGalleryLockPlan(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	current, _ := domain.NewGallery([]uuid.UUID{a, b})
	for _, tc := range []struct {
		name                      string
		update                    Field[[]uuid.UUID]
		active, activate, changed bool
		affected, retained        []uuid.UUID
		lockErr, wantErr          error
	}{
		{name: "absent", active: true},
		{name: "no-op", update: field([]uuid.UUID{a, b}), active: true},
		{name: "reorder", update: field([]uuid.UUID{b, a}), active: true, changed: true},
		{name: "replacement", update: field([]uuid.UUID{c, b}), active: true, changed: true, affected: []uuid.UUID{a, b, c}, retained: []uuid.UUID{c, b}},
		{name: "detach on deactivation", update: field([]uuid.UUID{}), changed: true, affected: []uuid.UUID{a, b}},
		{name: "reject empty active", update: field([]uuid.UUID{}), active: true, wantErr: ErrPublicationRequirements},
		{name: "explicit activation locks unchanged gallery", active: true, activate: true, affected: []uuid.UUID{a, b}, retained: []uuid.UUID{a, b}},
		{name: "activation checks new gallery", update: field([]uuid.UUID{c}), active: true, activate: true, changed: true, affected: []uuid.UUID{a, b, c}, retained: []uuid.UUID{c}},
		{name: "invalid retained image", update: field([]uuid.UUID{c}), affected: []uuid.UUID{a, b, c}, retained: []uuid.UUID{c}, lockErr: imagedomain.ErrImageNotReady, wantErr: imagedomain.ErrImageNotReady},
	} {
		t.Run(tc.name, func(t *testing.T) {
			locks := &galleryLocks{err: tc.lockErr}
			u := New(nil, nil, locks)
			gallery, changed, err := u.lockAndCheckGallery(t.Context(), current, tc.update, tc.activate, tc.active)
			if changed != tc.changed || !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v / %t / %v", gallery, changed, err)
			}
			if tc.changed && !slices.Equal(gallery, *tc.update.Value) {
				t.Fatalf("unexpected gallery order: %v", gallery)
			}
			if (locks.calls == 1) != (tc.affected != nil) || locks.calls > 1 ||
				!slices.Equal(locks.affected, tc.affected) || !slices.Equal(locks.retained, tc.retained) {
				t.Fatalf("locks: calls=%d, affected=%v, retained=%v", locks.calls, locks.affected, locks.retained)
			}
		})
	}
}
