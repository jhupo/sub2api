package handler

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type SupportTicketHandler struct{ svc *service.SupportTicketService }

func NewSupportTicketHandler(svc *service.SupportTicketService) *SupportTicketHandler {
	return &SupportTicketHandler{svc: svc}
}

func (h *SupportTicketHandler) Register(group *gin.RouterGroup, staff bool) {
	tickets := group.Group("/tickets")
	tickets.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "Sign in required")
			c.Abort()
			return
		}
		c.Set("ticketActor", service.TicketActor{ID: subject.UserID, Staff: staff})
	})
	tickets.GET("", h.list)
	tickets.GET("/:id", h.detail)
	if !staff {
		tickets.POST("", h.create)
	}
	tickets.POST("/:id/:action", h.update)
}

func ticketActor(c *gin.Context) service.TicketActor {
	actor, _ := c.MustGet("ticketActor").(service.TicketActor)
	return actor
}

func ticketID(c *gin.Context) int64 {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid ticket ID")
		return 0
	}
	return id
}

func (h *SupportTicketHandler) list(c *gin.Context) {
	page, size := response.ParsePagination(c)
	size = min(size, 100)
	items, total, err := h.svc.List(c.Request.Context(), ticketActor(c), c.Query("status"), c.Query("q"), page, size)
	if !response.ErrorFrom(c, err) {
		response.Paginated(c, items, total, page, size)
	}
}

func (h *SupportTicketHandler) detail(c *gin.Context) {
	id := ticketID(c)
	if id == 0 {
		return
	}
	t, err := h.svc.Detail(c.Request.Context(), ticketActor(c), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, t)
	}
}

func (h *SupportTicketHandler) create(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var input service.TicketInput
	if c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "Invalid ticket")
		return
	}
	id, err := h.svc.Create(c.Request.Context(), ticketActor(c).ID, input)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"id": id})
	}
}

func (h *SupportTicketHandler) update(c *gin.Context) {
	id := ticketID(c)
	if id == 0 {
		return
	}
	var input struct {
		Body string `json:"body"`
	}
	if c.Param("action") == "reply" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		if c.ShouldBindJSON(&input) != nil {
			response.BadRequest(c, "Invalid reply")
			return
		}
	}
	err := h.svc.Update(c.Request.Context(), ticketActor(c), id, c.Param("action"), input.Body)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"id": id})
	}
}
