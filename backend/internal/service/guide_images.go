package service

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	_ "golang.org/x/image/webp"
)

const GuideImageMaxBytes = 4 << 20

type GuideImageService struct {
	db       *sql.DB
	settings *SettingService
}

func NewGuideImageService(db *sql.DB, settings *SettingService) *GuideImageService {
	return &GuideImageService{db: db, settings: settings}
}

func (s *GuideImageService) Upload(ctx context.Context, raw []byte) (string, error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (kind != "png" && kind != "jpeg" && kind != "webp") || len(raw) > GuideImageMaxBytes || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 24000000 {
		return "", infraerrors.BadRequest("GUIDE_IMAGE_INVALID", "Use a PNG, JPEG or WebP image up to 4 MB and 24 megapixels.")
	}
	id := uuid.NewString()
	_, err = s.db.ExecContext(ctx, "INSERT INTO beginner_guide_images(id,mime,content) VALUES($1,$2,$3)", id, "image/"+kind, raw)
	return id, err
}

func (s *GuideImageService) Read(ctx context.Context, id string, preview bool) (string, []byte, error) {
	missing := infraerrors.NotFound("GUIDE_IMAGE_NOT_FOUND", "Guide image not found")
	if parsed, err := uuid.Parse(id); err != nil || parsed.String() != id {
		return "", nil, missing
	}
	if !preview {
		doc, err := s.settings.GetBeginnerGuide(ctx)
		if err != nil {
			return "", nil, err
		}
		visible := false
		for _, items := range doc.Published {
			for _, chapter := range items {
				if !chapter.Hidden && strings.Contains(chapter.Markdown, "/guide-images/"+id) {
					visible = true
					break
				}
			}
		}
		if !visible {
			return "", nil, missing
		}
	}
	var content []byte
	var mime string
	err := s.db.QueryRowContext(ctx, "SELECT mime,content FROM beginner_guide_images WHERE id=$1", id).Scan(&mime, &content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, missing
	}
	return mime, content, err
}
