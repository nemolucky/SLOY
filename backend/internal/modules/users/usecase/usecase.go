package usecase

type UseCase struct {
	profiles ProfileRepository
}

func New(repo ProfileRepository) *UseCase {
	return &UseCase{profiles: repo}
}
