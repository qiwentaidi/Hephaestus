package ai

import (
	"encoding/json"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"hephaestus-backend/pkg/auditmaterial"

	"github.com/gin-gonic/gin"
)

const materialMetadataLimit = 128 << 10

// bindAuditMaterial accepts the same JSON metadata for local uploads and URLs.
// A multipart request carries that JSON in "metadata" alongside one "file".
func bindAuditMaterial(c *gin.Context, target any) (*multipart.FileHeader, func(), error) {
	noCleanup := func() {}
	contentType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if contentType != "multipart/form-data" {
		return nil, noCleanup, c.ShouldBindJSON(target)
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, auditmaterial.MaxBytes+materialMetadataLimit)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		return nil, noCleanup, fmt.Errorf("无法读取上传材料（文件上限 256 MiB）")
	}
	form := c.Request.MultipartForm
	cleanup := func() { _ = form.RemoveAll() }
	metadata := form.Value["metadata"]
	if len(metadata) != 1 || len(metadata[0]) > materialMetadataLimit {
		return nil, cleanup, fmt.Errorf("缺少有效的材料参数")
	}
	if err := json.Unmarshal([]byte(metadata[0]), target); err != nil {
		return nil, cleanup, err
	}
	files := form.File["file"]
	if len(form.File) != 1 || len(files) != 1 {
		return nil, cleanup, fmt.Errorf("请选择一个材料文件")
	}
	return files[0], cleanup, nil
}

func receiveAuditMaterial(c *gin.Context, header *multipart.FileHeader, rawURL string) (*auditmaterial.File, error) {
	var file multipart.File
	var name string
	if header != nil {
		var err error
		file, err = header.Open()
		if err != nil {
			return nil, err
		}
		defer file.Close()
		name = header.Filename
	}
	return auditmaterial.Receive(c.Request.Context(), file, name, strings.TrimSpace(rawURL))
}

func InspectAPKMaterialHandler(c *gin.Context) {
	var req struct {
		MaterialURL string `json:"materialURL"`
	}
	header, cleanup, err := bindAuditMaterial(c, &req)
	defer cleanup()
	if err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	material, err := receiveAuditMaterial(c, header, req.MaterialURL)
	if err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	defer material.Close()
	report, err := material.InspectAPK()
	if err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": report})
}
