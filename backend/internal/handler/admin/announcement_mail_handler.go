package admin

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AnnouncementHandler) PreviewMail(c *gin.Context) {
	var req service.AnnouncementMailContent
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid message")
		return
	}
	result, err := h.mail.Preview(c.Request.Context(), req)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *AnnouncementHandler) ReviewMail(c *gin.Context) {
	var req service.AnnouncementMailRequest
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid mail request")
		return
	}
	review, err := h.mail.Review(c.Request.Context(), req)
	if !response.ErrorFrom(c, err) {
		response.Success(c, review)
	}
}

func (h *AnnouncementHandler) TestMail(c *gin.Context) {
	var req struct {
		service.AnnouncementMailContent
		Address string `json:"address" binding:"required,email"`
	}
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid test recipient")
		return
	}
	err := h.mail.Test(c.Request.Context(), req.AnnouncementMailContent, req.Address)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"sent": true})
	}
}

func (h *AnnouncementHandler) CreateMail(c *gin.Context) {
	actor, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not found in context")
		return
	}
	var req struct {
		service.AnnouncementMailRequest
		RequestID   string `json:"request_id" binding:"required,uuid"`
		Fingerprint string `json:"fingerprint" binding:"required,len=64"`
	}
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Review the mail job before sending")
		return
	}
	id, err := h.mail.Create(c.Request.Context(), actor.UserID, req.AnnouncementMailRequest, req.RequestID, req.Fingerprint)
	if !response.ErrorFrom(c, err) {
		response.Accepted(c, gin.H{"id": id})
	}
}

func (h *AnnouncementHandler) ListMail(c *gin.Context) {
	page, size := response.ParsePagination(c)
	jobs, total, err := h.mail.Jobs(c.Request.Context(), page, size)
	if !response.ErrorFrom(c, err) {
		response.Paginated(c, jobs, total, page, size)
	}
}

func (h *AnnouncementHandler) ControlMail(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid mail job ID")
		return
	}
	var pace *service.MailPacing
	if c.Request.ContentLength != 0 {
		var req struct {
			Pacing *service.MailPacing `json:"pacing"`
		}
		if c.ShouldBindJSON(&req) != nil {
			response.BadRequest(c, "Invalid pacing")
			return
		}
		pace = req.Pacing
	}
	err = h.mail.ControlWithPacing(c.Request.Context(), id, c.Param("action"), pace)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"id": id})
	}
}

func (h *AnnouncementHandler) ListMailRecipients(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid mail job ID")
		return
	}
	page, size := response.ParsePagination(c)
	items, total, err := h.mail.MailRecipients(c.Request.Context(), id, c.Query("status"), page, size)
	if !response.ErrorFrom(c, err) {
		response.Paginated(c, items, total, page, size)
	}
}

func (h *AnnouncementHandler) CouponPolicy(c *gin.Context) {
	p, err := h.mail.CouponPolicy(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, p)
	}
}

func (h *AnnouncementHandler) UpdateCouponPolicy(c *gin.Context) {
	actor, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not found in context")
		return
	}
	var req service.RechargeCouponPolicy
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid coupon policy")
		return
	}
	err := h.mail.SaveCouponPolicy(c.Request.Context(), req, actor.UserID)
	if !response.ErrorFrom(c, err) {
		response.Success(c, req)
	}
}

func (h *AnnouncementHandler) MailChannels(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	items, err := h.mail.Channels(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, items)
	}
}

func (h *AnnouncementHandler) SaveMailChannel(c *gin.Context) {
	var req struct {
		service.MailChannelConfig
		Password string `json:"password"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid SMTP channel")
		return
	}
	id, err := h.mail.SaveChannel(c.Request.Context(), req.MailChannelConfig, req.Password)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"id": id})
	}
}

func (h *AnnouncementHandler) DeleteMailChannel(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	revision, revErr := strconv.ParseInt(c.Query("revision"), 10, 64)
	if err != nil || revErr != nil || id <= 1 || revision <= 0 {
		response.BadRequest(c, "Invalid SMTP channel")
		return
	}
	if !response.ErrorFrom(c, h.mail.DeleteChannel(c.Request.Context(), id, revision)) {
		response.Success(c, gin.H{"id": id})
	}
}

func (h *AnnouncementHandler) TestMailChannel(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid SMTP channel")
		return
	}
	result, err := h.mail.TestChannel(c.Request.Context(), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}
