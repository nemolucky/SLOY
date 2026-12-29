package processing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"

	"github.com/nemolucky/SLOY/backend/internal/config"
)

var (
	ErrUnsupportedFormat = errors.New("unsupported image format")
	ErrInvalidImage      = errors.New("invalid image")
	ErrLimitExceeded     = errors.New("image processing limit exceeded")
	ErrProcessing        = errors.New("image processing failed")
)

type Result struct {
	Data        []byte
	ContentType string
	SizeBytes   int64
	Width       int
	Height      int
}

type Processor struct {
	limits  config.ImagesConfig
	slots   chan struct{}
	waiters chan struct{}
}

func New(limits config.ImagesConfig) (*Processor, error) {
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	return &Processor{
		limits:  limits,
		slots:   make(chan struct{}, limits.MaxConcurrentProcessing),
		waiters: make(chan struct{}, limits.MaxConcurrentProcessing),
	}, nil
}

func (p *Processor) Process(ctx context.Context, input io.Reader) (Result, error) {
	var result Result
	err := p.ProcessAndUse(ctx, input, func(processed Result) error {
		result = processed
		return nil
	})
	return result, err
}

// ProcessAndUse holds the processing slot until use releases the output buffer.
func (p *Processor) ProcessAndUse(ctx context.Context, input io.Reader, use func(Result) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if input == nil {
		return ErrInvalidImage
	}
	if err := p.acquire(ctx); err != nil {
		return err
	}
	defer func() { <-p.slots }()
	result, err := p.process(ctx, input)
	if err != nil {
		return err
	}
	return use(result)
}

func (p *Processor) process(ctx context.Context, input io.Reader) (Result, error) {
	data, err := io.ReadAll(io.LimitReader(contextReader{ctx: ctx, reader: input}, p.limits.MaxSizeBytes+1))
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		return Result{}, fmt.Errorf("%w: read input: %w", ErrProcessing, err)
	}
	if int64(len(data)) > p.limits.MaxSizeBytes {
		return Result{}, ErrLimitExceeded
	}
	header, decode, err := inspect(data)
	if err != nil {
		return Result{}, err
	}
	if err := p.checkDimensions(header.Width, header.Height); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	decoded, err := decode(bytes.NewReader(data))
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		return Result{}, fmt.Errorf("%w: decode: %v", ErrInvalidImage, err)
	}
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if err := p.checkDimensions(width, height); err != nil {
		return Result{}, err
	}
	if width != header.Width || height != header.Height {
		return Result{}, ErrInvalidImage
	}
	return p.encode(ctx, decoded, width, height)
}

func (p *Processor) acquire(ctx context.Context) error {
	select {
	case p.slots <- struct{}{}:
		return nil
	default:
	}
	// At most one waiting caller per processing slot.
	select {
	case p.waiters <- struct{}{}:
		defer func() { <-p.waiters }()
	default:
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrLimitExceeded
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case p.slots <- struct{}{}:
		return nil
	}
}

func (p *Processor) checkDimensions(width, height int) error {
	if width <= 0 || height <= 0 {
		return ErrInvalidImage
	}
	if width > p.limits.MaxWidth || height > p.limits.MaxHeight || int64(width) > p.limits.MaxPixels/int64(height) {
		return ErrLimitExceeded
	}
	return nil
}

func (p *Processor) encode(ctx context.Context, decoded image.Image, width, height int) (Result, error) {
	writer := outputBuffer{ctx: ctx, limit: p.limits.MaxOutputSizeBytes}
	contentType := "image/png"
	var err error
	if opaque, ok := decoded.(interface{ Opaque() bool }); ok && opaque.Opaque() {
		contentType = "image/jpeg"
		err = jpeg.Encode(&writer, decoded, &jpeg.Options{Quality: p.limits.JPEGQuality})
	} else {
		err = png.Encode(&writer, decoded)
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if errors.Is(err, ErrLimitExceeded) {
		return Result{}, ErrLimitExceeded
	}
	if err != nil {
		return Result{}, fmt.Errorf("%w: encode: %v", ErrProcessing, err)
	}
	if writer.buffer.Len() == 0 {
		return Result{}, ErrProcessing
	}
	return Result{Data: writer.buffer.Bytes(), ContentType: contentType, SizeBytes: int64(writer.buffer.Len()), Width: width, Height: height}, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(p)
	if err == nil && r.ctx.Err() != nil {
		return n, r.ctx.Err()
	}
	return n, err
}

type outputBuffer struct {
	buffer bytes.Buffer
	ctx    context.Context
	limit  int64
}

func (w *outputBuffer) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if int64(len(p)) > w.limit-int64(w.buffer.Len()) {
		return 0, ErrLimitExceeded
	}
	return w.buffer.Write(p)
}
