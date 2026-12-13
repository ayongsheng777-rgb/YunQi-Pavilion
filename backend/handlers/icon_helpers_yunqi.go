//go:build !arm

package handlers

import (
	"bytes"
	"fmt"
	"image"

	"github.com/deepteams/webp"
	"golang.org/x/image/draw"
)

// invalidateIconURLCacheByPaths 上游用于失效图标 URL 缓存；云栖阁没有这层缓存，空实现。
func invalidateIconURLCacheByPaths(paths map[string]struct{}) {}

// resizeRasterToWebPPreview 把过大的位图图标缩到 maxDim 以内并转 WebP，供图标发现预览内联展示。
func resizeRasterToWebPPreview(content []byte, contentType string, ext string, maxDim int) ([]byte, string, string, bool, error) {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp":
	default:
		return content, contentType, ext, false, nil
	}
	img, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return content, contentType, ext, false, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if maxDim > 0 && (w > maxDim || h > maxDim) {
		scale := float64(maxDim) / float64(w)
		if hs := float64(maxDim) / float64(h); hs < scale {
			scale = hs
		}
		nw := int(float64(w) * scale)
		nh := int(float64(h) * scale)
		if nw < 1 {
			nw = 1
		}
		if nh < 1 {
			nh = 1
		}
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)
		img = dst
	}
	if webPQuality < 1 {
		webPQuality = 1
	}
	if webPQuality > 100 {
		webPQuality = 100
	}
	var out bytes.Buffer
	if err := webp.Encode(&out, img, &webp.Options{Quality: float32(webPQuality)}); err != nil {
		return content, contentType, ext, false, err
	}
	if out.Len() == 0 {
		return content, contentType, ext, false, fmt.Errorf("empty webp output")
	}
	return out.Bytes(), "image/webp", ".webp", true, nil
}
