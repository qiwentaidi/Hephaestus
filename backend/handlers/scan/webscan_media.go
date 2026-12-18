package scan

import (
	"errors"
	"hephaestus-backend/handlers/agent"
	"hephaestus-backend/pkg/agentasset"
	"hephaestus-backend/pkg/config"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/safefile"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// FaviconHandler 提供favicon文件访问接口
// 使用接口方式提供favicon访问，便于后续扩展支持对象存储（OSS、S3等）
func FaviconHandler(c *gin.Context) {
	faviconPath, ok := scanAssetRequestPath(c, "favicon")
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的favicon路径"})
		return
	}
	if serveScanAsset(c, config.GetScanAssetDir("favicon"), faviconPath, faviconContentType(faviconPath)) {
		return
	}
	loadScanAssetFromDB(c, "favicon", faviconPath, func(name string) string {
		return agent.DetectAgentScanAssetContentType("favicon", name)
	})
}

// ScreenshotHandler 提供截图文件访问接口
// 使用接口方式提供截图访问，便于后续扩展支持对象存储（OSS、S3等）
func ScreenshotHandler(c *gin.Context) {
	screenshotPath, ok := scanAssetRequestPath(c, "screenshot")
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的截图路径"})
		return
	}
	if serveScanAsset(c, config.GetScanAssetDir("screenshot"), screenshotPath, screenshotContentTypeByName(screenshotPath)) {
		return
	}
	loadScanAssetFromDB(c, "screenshot", screenshotPath, screenshotContentTypeByName)
}

// scanAssetRequestPath normalizes the *path parameter into a single asset file
// name. It never contains a directory component, so the only way it can leave
// the asset directory is a symlink, which safefile refuses.
func scanAssetRequestPath(c *gin.Context, kind string) (string, bool) {
	name := strings.TrimPrefix(c.Param("path"), "/")
	name = strings.TrimPrefix(name, kind+"/")
	if name == "" || strings.Contains(name, "..") {
		return "", false
	}
	name = agentasset.NormalizeScanAssetFilename(strings.ReplaceAll(name, "\\", "/"))
	if name == "" {
		return "", false
	}
	return name, true
}

// serveScanAsset serves a local asset file when it exists. It returns false when
// the file is absent so the caller can fall back to the database copy. A symlink
// that points outside the asset directory is refused instead of served: the
// executor shares the data volume, so a target payload can plant one.
func serveScanAsset(c *gin.Context, dir, name, contentType string) bool {
	file, err := safefile.Open(dir, name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false
		}
		c.JSON(http.StatusForbidden, gin.H{"error": "访问被拒绝"})
		return true
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		c.JSON(http.StatusForbidden, gin.H{"error": "访问被拒绝"})
		return true
	}
	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "public, max-age=86400")
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), file)
	return true
}

// loadScanAssetFromDB serves the database copy when no local file exists.
func loadScanAssetFromDB(c *gin.Context, kind, name string, fallbackContentType func(string) string) {
	db, dbErr := database.GetDB()
	if dbErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取数据库连接失败: " + dbErr.Error()})
		return
	}
	var asset database.ScanAssetFile
	if err := db.Select("content_type", "data").
		Where("asset_type = ? AND file_name = ?", kind, name).
		First(&asset).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "文件不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取数据库文件失败: " + err.Error()})
		return
	}
	contentType := strings.TrimSpace(asset.ContentType)
	if contentType == "" {
		contentType = fallbackContentType(name)
	}
	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, contentType, asset.Data)
}

func faviconContentType(name string) string {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	case ".webp":
		return "image/webp"
	default:
		return "image/x-icon"
	}
}

func screenshotContentTypeByName(name string) string {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".ico":
		return "image/x-icon"
	default:
		return "image/png"
	}
}
