package http

import (
	"context"
	"errors"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"time"

	images "github.com/nemolucky/SLOY/backend/internal/modules/images/domain"
	"github.com/nemolucky/SLOY/backend/internal/transport/http/middleware"
	"github.com/nemolucky/SLOY/backend/internal/transport/httprequest"
	"github.com/nemolucky/SLOY/backend/internal/transport/httpresponse"
)

const multipartOverhead = 64 << 10

func (h *Handler) listImages(w http.ResponseWriter, r *http.Request) {
	q, err := query(r, "unused_only offset limit")
	if err != nil {
		writeError(w, err)
		return
	}
	unused, err := optionalBool(q, "unused_only")
	if err != nil {
		writeError(w, err)
		return
	}
	offset, limit, err := pageQuery(q)
	if err != nil {
		writeError(w, err)
		return
	}
	result, err := h.catalog.ListAdminImages(r.Context(), unused != nil && *unused, offset, limit)
	items := make([]adminImage, 0, len(result.Items))
	for _, i := range result.Items {
		items = append(items, adminImage{uploadedImage{i.ID, i.ContentType, i.SizeBytes, i.CreatedAt.UTC()}, i.IsReferenced})
	}
	send(w, 200, page[adminImage]{items, pagination{result.Offset, result.Limit, result.HasMore}}, err)
}
func (h *Handler) deleteImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	send(w, 204, nil, h.catalog.DeleteAdminImage(r.Context(), id))
}

func (h *Handler) uploadImage(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.PrincipalFromContext(r.Context())
	if !ok {
		httpresponse.AuthError(w, 401)
		return
	}
	if _, err := query(r, ""); err != nil {
		writeError(w, err)
		return
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(r.Header.Values("Content-Type")) != 1 || media != "multipart/form-data" {
		writeError(w, httprequest.ErrUnsupportedMediaType)
		return
	}
	boundary := params["boundary"]
	if err != nil || len(boundary) == 0 || len(boundary) > 70 {
		writeError(w, errRequest)
		return
	}

	select {
	case h.uploads <- struct{}{}:
		defer func() { <-h.uploads }()
	default:
		writeError(w, errUploadBusy)
		return
	}

	if err := r.Context().Err(); err != nil {
		return
	}
	file, err := h.stageUpload(w, r, boundary)
	if err != nil {
		writeError(w, err)
		return
	}
	defer h.discardStaging(r.Context(), file)
	if r.Context().Err() != nil {
		return
	}
	image, err := h.uploader.Upload(r.Context(), principal.AccountID, images.VisibilityPublic, file)
	if err != nil {
		writeError(w, err)
		return
	}
	if image == nil || image.Validate() != nil || image.Status != images.StatusReady || !image.UploadCompleted {
		writeError(w, errInvalidUploadResult)
		return
	}
	send(w, 201, uploadedImage{image.ID, *image.ContentType, *image.SizeBytes, image.CreatedAt.UTC()}, nil)
}

var errInvalidUploadResult = errors.New("invalid image upload result")

func (h *Handler) discardStaging(ctx context.Context, file *os.File) {
	if err := file.Close(); err != nil {
		h.log.WarnContext(ctx, "catalog staging cleanup failed", "stage", "close", "category", "filesystem")
	}
	if err := os.Remove(file.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
		h.log.WarnContext(ctx, "catalog staging cleanup failed", "stage", "remove", "category", "filesystem")
	}
}

func (h *Handler) stageUpload(w http.ResponseWriter, r *http.Request, boundary string) (*os.File, error) {
	controller := http.NewResponseController(w)
	// Interrupt a stalled read without replacing an earlier server deadline.
	done := make(chan struct{})
	timer := time.AfterFunc(10*time.Second, func() {
		defer close(done)
		_ = controller.SetReadDeadline(time.Now())
	})
	defer func() {
		if !timer.Stop() {
			<-done
		}
	}()
	bodyLimit := min(h.maxFile, math.MaxInt64-multipartOverhead) + multipartOverhead
	if r.ContentLength > bodyLimit {
		return nil, errPayload
	}
	body := http.MaxBytesReader(w, r.Body, bodyLimit)
	// Bound the first header before allowing the multipart parser to read file data.
	header := &io.LimitedReader{R: body, N: multipartOverhead}
	reader := multipart.NewReader(header, boundary)
	part, err := reader.NextRawPart()
	if err != nil {
		if header.N == 0 {
			return nil, errPayload
		}
		return nil, multipartError(err)
	}
	if part.FormName() != "file" || part.FileName() == "" || part.Header.Get("Content-Transfer-Encoding") != "" {
		return nil, errRequest
	}
	firstRead := int64(multipartOverhead) - header.N
	header.N = bodyLimit - firstRead

	file, err := os.CreateTemp("", "sloy-catalog-upload-*")
	if err != nil {
		return nil, err
	}
	staged := false
	defer func() {
		if !staged {
			h.discardStaging(r.Context(), file)
		}
	}()
	n, err := io.Copy(file, io.LimitReader(part, h.maxFile+1))
	if err != nil {
		var filesystem *os.PathError
		if errors.As(err, &filesystem) {
			return nil, err
		}
		return nil, multipartError(err)
	}
	if n > h.maxFile {
		return nil, errPayload
	}
	if n == 0 {
		return nil, errRequest
	}

	// Require the closing boundary and bound any trailing headers or epilogue.
	consumed := bodyLimit - header.N
	remaining := int64(multipartOverhead) - (consumed - n)
	if remaining < 0 {
		return nil, errPayload
	}
	header.N = remaining + 1
	if _, err := reader.NextRawPart(); err != io.EOF {
		if err == nil {
			return nil, errRequest
		}
		if header.N == 0 {
			return nil, errPayload
		}
		return nil, multipartError(err)
	}
	if _, err := io.Copy(io.Discard, header); err != nil {
		return nil, multipartError(err)
	}
	if header.N == 0 {
		return nil, errPayload
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	staged = true
	return file, nil
}
