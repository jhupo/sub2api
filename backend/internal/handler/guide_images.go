package handler

import (
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type GuideImageHandler struct{ svc *service.GuideImageService }

func NewGuideImageHandler(svc *service.GuideImageService) *GuideImageHandler {
	return &GuideImageHandler{svc: svc}
}

func (h *GuideImageHandler) Upload(c *gin.Context) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, service.GuideImageMaxBytes))
	if err != nil {
		response.BadRequest(c, "Invalid image or file exceeds 4 MB")
		return
	}
	id, err := h.svc.Upload(c.Request.Context(), raw)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"id": id})
	}
}

func (h *GuideImageHandler) Get(c *gin.Context) { h.read(c, false) }

func (h *GuideImageHandler) Preview(c *gin.Context) { h.read(c, true) }

func (h *GuideImageHandler) read(c *gin.Context, preview bool) {
	mime, raw, err := h.svc.Read(c.Request.Context(), c.Param("id"), preview)
	if response.ErrorFrom(c, err) {
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, mime, raw)
}
