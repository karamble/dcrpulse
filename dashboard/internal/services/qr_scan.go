// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"errors"
	"image"
	_ "image/jpeg" // camera frames arrive as JPEG
	_ "image/png"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// The browser has no QR decoder of its own, so the camera scanner sends its
// frames here: one still picture in, the text of the QR code on it out.

const (
	// MaxQRImageBytes caps an encoded camera frame.
	MaxQRImageBytes = 512 << 10
	// maxQRImageSide caps the width and height of a frame, which bounds the
	// work of the decoder.
	maxQRImageSide = 1920
)

// ErrNotAnImage marks scan input that is not a JPEG or PNG within the limits.
var ErrNotAnImage = errors.New("not a JPEG or PNG picture within the size limits")

// DecodeQRImage returns the text of the QR code on a picture, or "" when
// none can be read from it.
func DecodeQRImage(data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxQRImageBytes {
		return "", ErrNotAnImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxQRImageSide || cfg.Height > maxQRImageSide {
		return "", ErrNotAnImage
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", ErrNotAnImage
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", nil
	}
	hints := map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true}
	result, err := qrcode.NewQRCodeReader().Decode(bmp, hints)
	if err != nil {
		return "", nil
	}
	return result.GetText(), nil
}
