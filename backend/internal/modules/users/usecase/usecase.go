package usecase

type UseCase struct {
	profiles ProfileRepository
	accounts AccountGuard
	tx       TransactionManager
}

func New(repo ProfileRepository, accounts AccountGuard, tx TransactionManager) *UseCase {
	return &UseCase{profiles: repo, accounts: accounts, tx: tx}
}
