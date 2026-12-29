package usecase_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/users/usecase"
)

type profileRepo struct {
	usecase.ProfileRepository
	profile       *domain.Profile
	err           error
	reads, writes int
	id            uuid.UUID
	update        usecase.ProfileUpdate
}

func (r *profileRepo) GetByID(_ context.Context, id uuid.UUID) (*domain.Profile, error) {
	r.reads++
	r.id = id
	return r.profile, r.err
}

func (r *profileRepo) UpdateProfile(_ context.Context, id uuid.UUID, update usecase.ProfileUpdate) (*domain.Profile, error) {
	r.writes++
	r.id = id
	r.update = update
	return r.profile, r.err
}

func TestGetProfile(t *testing.T) {
	id := uuid.New()
	profile := &domain.Profile{ID: id}
	failure := errors.New("read failed")
	for _, tc := range []struct {
		name             string
		id               uuid.UUID
		result           *domain.Profile
		repoErr, wantErr error
		reads            int
	}{
		{"success", id, profile, nil, nil, 1},
		{"missing", id, nil, domain.ErrProfileNotFound, domain.ErrProfileNotFound, 1},
		{"zero ID", uuid.Nil, nil, nil, domain.ErrInvalidProfile, 0},
		{"repository error", id, nil, failure, failure, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &profileRepo{profile: tc.result, err: tc.repoErr}
			got, err := usecase.New(repo, repo, repo).GetProfile(t.Context(), tc.id)
			if got != tc.result || !errors.Is(err, tc.wantErr) || repo.reads != tc.reads || repo.writes != 0 || repo.id != tc.id {
				t.Fatalf("profile=%v err=%v repo=%+v", got, err, repo)
			}
		})
	}
}

func set(value string) usecase.FieldUpdate {
	return usecase.FieldUpdate{Set: true, Value: &value}
}

func TestUpdateProfile(t *testing.T) {
	id := uuid.New()
	clear := usecase.FieldUpdate{Set: true}
	invalid := "bad"
	for _, tc := range []struct {
		name        string
		input, want usecase.ProfileUpdate
	}{
		{"single field", usecase.ProfileUpdate{FirstName: set(" 李 "), Phone: usecase.FieldUpdate{Value: &invalid}}, usecase.ProfileUpdate{FirstName: set("李")}},
		{"multiple fields", usecase.ProfileUpdate{
			FirstName: set(" АнНа "), LastName: set(" Ли "), MiddleName: set(" Мария "),
			Phone: set(" +79991234567 "), Telegram: set(" Ab_12 "),
		}, usecase.ProfileUpdate{
			FirstName: set("АнНа"), LastName: set("Ли"), MiddleName: set("Мария"),
			Phone: set("+79991234567"), Telegram: set("Ab_12"),
		}},
		{"clear only", usecase.ProfileUpdate{Phone: clear}, usecase.ProfileUpdate{Phone: clear}},
		{"clear and set", usecase.ProfileUpdate{MiddleName: clear, Telegram: set(" alice ")}, usecase.ProfileUpdate{MiddleName: clear, Telegram: set("alice")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &profileRepo{profile: &domain.Profile{ID: id}}
			got, err := usecase.New(repo, repo, repo).UpdateProfile(t.Context(), id, 1, tc.input)
			if err != nil || got != repo.profile || repo.id != id || repo.reads != 0 || repo.writes != 1 || !reflect.DeepEqual(repo.update, tc.want) {
				t.Fatalf("profile=%v err=%v repo=%+v", got, err, repo)
			}
		})
	}
}

func TestInvalidUpdateSkipsRepository(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		name   string
		id     uuid.UUID
		update usecase.ProfileUpdate
	}{
		{"zero ID", uuid.Nil, usecase.ProfileUpdate{FirstName: set("Анна")}},
		{"empty", id, usecase.ProfileUpdate{}},
		{"blank name", id, usecase.ProfileUpdate{LastName: set(" ")}},
		{"invalid phone", id, usecase.ProfileUpdate{FirstName: set(" Анна "), Phone: set("123")}},
		{"invalid telegram", id, usecase.ProfileUpdate{Telegram: set("@alice")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &profileRepo{}
			got, err := usecase.New(repo, repo, repo).UpdateProfile(t.Context(), tc.id, 1, tc.update)
			if got != nil || !errors.Is(err, domain.ErrInvalidProfile) || repo.reads != 0 || repo.writes != 0 {
				t.Fatalf("profile=%v err=%v repo=%+v", got, err, repo)
			}
		})
	}
}

func TestUpdateProfileRepositoryErrors(t *testing.T) {
	for _, failure := range []error{domain.ErrProfileNotFound, errors.New("write failed")} {
		repo := &profileRepo{err: failure}
		got, err := usecase.New(repo, repo, repo).UpdateProfile(t.Context(), uuid.New(), 1, usecase.ProfileUpdate{FirstName: set("Анна")})
		if got != nil || !errors.Is(err, failure) || repo.reads != 0 || repo.writes != 1 {
			t.Fatalf("profile=%v err=%v repo=%+v", got, err, repo)
		}
	}
}

func (*profileRepo) AuthorizeProfileUpdate(context.Context, uuid.UUID, int64) error   { return nil }
func (*profileRepo) WithTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
