package httpapi

import "github.com/nemolucky/SLOY/backend/internal/modules/notifications/domain"

type CreateRequest struct {
	Name string `json:"name"`
}
type Response struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func response(v domain.Item) Response { return Response{ID: v.ID, Name: v.Name} }
