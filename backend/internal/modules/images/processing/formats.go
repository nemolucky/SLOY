package processing

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"
	"golang.org/x/image/webp"
)

func inspect(data []byte) (image.Config, func(io.Reader) (image.Image, error), error) {
	if len(data) == 0 {
		return image.Config{}, nil, ErrInvalidImage
	}
	reader := bytes.NewReader(data)
	var header image.Config
	var decode func(io.Reader) (image.Image, error)
	var err error
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		header, err = jpeg.DecodeConfig(reader)
		decode = jpeg.Decode
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		if err := inspectPNG(data[8:]); err != nil {
			return image.Config{}, nil, err
		}
		header, err = png.DecodeConfig(reader)
		decode = png.Decode
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		header, err = inspectWebP(data)
		decode = webp.Decode
	default:
		return image.Config{}, nil, ErrUnsupportedFormat
	}
	if err != nil {
		return image.Config{}, nil, fmt.Errorf("image header: %w", err)
	}
	return header, decode, nil
}

func inspectPNG(chunks []byte) error {
	for len(chunks) >= 12 {
		size := uint64(binary.BigEndian.Uint32(chunks[:4]))
		if size > uint64(len(chunks)-12) {
			return ErrInvalidImage
		}
		switch string(chunks[4:8]) {
		case "acTL", "fcTL", "fdAT":
			return ErrUnsupportedFormat
		case "IEND":
			if size == 0 && len(chunks) == 12 {
				return nil
			}
			return ErrInvalidImage
		}
		chunks = chunks[12+int(size):]
	}
	return ErrInvalidImage
}

func inspectWebP(data []byte) (image.Config, error) {
	if uint64(binary.LittleEndian.Uint32(data[4:8]))+8 != uint64(len(data)) {
		return image.Config{}, ErrInvalidImage
	}
	var canvas, frame image.Config
	for chunks := data[12:]; len(chunks) > 0; {
		if len(chunks) < 8 {
			return image.Config{}, ErrInvalidImage
		}
		size := uint64(binary.LittleEndian.Uint32(chunks[4:8]))
		padded := size + size%2
		if padded > uint64(len(chunks)-8) {
			return image.Config{}, ErrInvalidImage
		}
		payload := chunks[8 : 8+int(size)]
		switch string(chunks[:4]) {
		case "ANIM", "ANMF":
			return image.Config{}, ErrUnsupportedFormat
		case "VP8X":
			if size != 10 || canvas.Width != 0 || frame.Width != 0 {
				return image.Config{}, ErrInvalidImage
			}
			if payload[0]&0x02 != 0 {
				return image.Config{}, ErrUnsupportedFormat
			}
			canvas.Width = 1 + int(payload[4]) + (int(payload[5]) << 8) + (int(payload[6]) << 16)
			canvas.Height = 1 + int(payload[7]) + (int(payload[8]) << 8) + (int(payload[9]) << 16)
		case "VP8 ", "VP8L":
			if frame.Width != 0 {
				return image.Config{}, ErrInvalidImage
			}
			var err error
			frame, err = webPFrameConfig(string(chunks[:4]), payload)
			if err != nil {
				return image.Config{}, ErrInvalidImage
			}
		}
		chunks = chunks[8+int(padded):]
	}
	// A VP8X canvas can describe alpha allocation, independently of the frame header.
	if frame.Width <= 0 || frame.Height <= 0 ||
		(canvas.Width != 0 && (frame.Width != canvas.Width || frame.Height != canvas.Height)) {
		return image.Config{}, ErrInvalidImage
	}
	return frame, nil
}

func webPFrameConfig(kind string, payload []byte) (image.Config, error) {
	reader := bytes.NewReader(payload)
	if kind == "VP8L" {
		return vp8l.DecodeConfig(reader)
	}
	decoder := vp8.NewDecoder()
	decoder.Init(reader, len(payload))
	header, err := decoder.DecodeFrameHeader()
	return image.Config{Width: header.Width, Height: header.Height}, err
}
