//go:build arm

package handlers

// invalidateIconURLCacheByPaths 上游用于失效图标 URL 缓存；云栖阁没有这层缓存，空实现。
func invalidateIconURLCacheByPaths(paths map[string]struct{}) {}

// resizeRasterToWebPPreview ARM 32 位回退：不做缩放转换。
func resizeRasterToWebPPreview(content []byte, contentType string, ext string, maxDim int) ([]byte, string, string, bool, error) {
	return content, contentType, ext, false, nil
}
