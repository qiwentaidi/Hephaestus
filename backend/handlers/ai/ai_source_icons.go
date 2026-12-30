package ai

import (
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"hephaestus-backend/pkg/database"
)

var sourceIconFilename = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)

// ResolveSourceIconsHandler only looks up locally indexed icons. Never contact
// a model-supplied host or forward a remote favicon URL to the browser.
func ResolveSourceIconsHandler(c *gin.Context) {
	var req struct {
		Hosts []string `json:"hosts"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Hosts) == 0 || len(req.Hosts) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid source hosts"})
		return
	}
	db, err := database.GetDB()
	if err != nil {
		assetReferenceError(c, err)
		return
	}
	icons, err := lookupSourceIcons(db.WithContext(c.Request.Context()), req.Hosts)
	if err != nil {
		assetReferenceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": icons})
}

func lookupSourceIcons(db *gorm.DB, hosts []string) (map[string]string, error) {
	var rows []struct{ Host, Favicon string }
	err := db.Model(&database.FingerprintInfo{}).
		Select("host, MAX(favicon) AS favicon").Where("host IN ? AND favicon <> '' AND favicon NOT LIKE '%:%'", hosts).Group("host").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	icons := map[string]string{}
	for _, row := range rows {
		name := path.Base(strings.ReplaceAll(row.Favicon, `\`, "/"))
		if sourceIconFilename.MatchString(name) && !strings.Contains(name, "..") {
			icons[row.Host] = name
		}
	}
	return icons, nil
}
