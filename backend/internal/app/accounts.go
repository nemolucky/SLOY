package app

import accountshttp "github.com/nemolucky/SLOY/backend/internal/modules/accounts/transport/http"

func newAccountsHandler(reader accountshttp.UseCase, auth *authHTTP) *accountshttp.Handler {
	return accountshttp.NewHandler(reader, auth.usecase, auth.cookies)
}
