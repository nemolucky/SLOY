package usecase

type UseCase struct {
	accounts Repository
}

func New(accounts Repository) *UseCase {
	return &UseCase{accounts: accounts}
}
