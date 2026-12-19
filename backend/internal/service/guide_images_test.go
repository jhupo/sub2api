//go:build unit

package service

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBeginnerGuideChapterVisibility(t *testing.T) {
	content := guideTestContent("Legacy content")
	content["zh"]["custom-my-guide"] = BeginnerGuideChapter{Title: "Added", Markdown: "New", Position: 1}
	content["zh"]["codex"] = BeginnerGuideChapter{Hidden: true, Position: 2, UseDefault: true}
	content["zh"]["billing"] = BeginnerGuideChapter{Title: "Changed", UseDefault: true, Position: 3}
	svc := &SettingService{settingRepo: &beginnerGuideSettingRepo{}}
	doc, err := svc.UpdateBeginnerGuide(context.Background(), 0, content, true)
	require.NoError(t, err)
	visible := doc.ForReader().Content["zh"]
	require.Equal(t, 1, visible["custom-my-guide"].Position)
	require.Equal(t, "Legacy content", visible["quickstart"].Title)
	require.Equal(t, BeginnerGuideChapter{Hidden: true}, visible["codex"])
	require.True(t, visible["billing"].UseDefault)
	require.Equal(t, 2, doc.Draft["zh"]["codex"].Position)
	content["zh"]["custom-my-guide"] = BeginnerGuideChapter{UseDefault: true}
	require.Error(t, validateBeginnerGuide(content))
}

func TestBeginnerGuideImageVisibility(t *testing.T) {
	dsn := os.Getenv("SUB2API_FEATURE_TEST_DSN")
	if dsn == "" {
		t.Skip("local postgres required")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	raw, err := os.ReadFile("../../migrations/258_guide_images.sql")
	require.NoError(t, err)
	_, err = db.Exec(strings.ReplaceAll(string(raw), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	require.NoError(t, err)
	ctx := context.Background()
	settings := &SettingService{settingRepo: &beginnerGuideSettingRepo{}}
	svc := NewGuideImageService(db, settings)
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	_, err = svc.Upload(ctx, []byte("invalid"))
	require.Error(t, err)
	id, err := svc.Upload(ctx, encoded.Bytes())
	require.NoError(t, err)
	mime, data, err := svc.Read(ctx, id, true)
	require.NoError(t, err)
	require.Equal(t, "image/png", mime)
	require.Equal(t, encoded.Bytes(), data)
	chapter := BeginnerGuideChapter{Title: "Unpublished", Markdown: "![example](/guide-images/" + id + ")"}
	content := BeginnerGuideContent{"zh": {"custom-example": chapter}}
	doc, err := settings.UpdateBeginnerGuide(ctx, 0, content, false)
	require.NoError(t, err)
	require.Empty(t, doc.ForReader().Content)
	_, _, err = svc.Read(ctx, id, false)
	require.Error(t, err)
	doc, err = settings.UpdateBeginnerGuide(ctx, doc.Revision, content, true)
	require.NoError(t, err)
	_, data, err = svc.Read(ctx, id, false)
	require.NoError(t, err)
	require.Equal(t, encoded.Bytes(), data)
	chapter.Hidden = true
	content["zh"]["custom-example"] = chapter
	doc, err = settings.UpdateBeginnerGuide(ctx, doc.Revision, content, true)
	require.NoError(t, err)
	require.Equal(t, BeginnerGuideChapter{Hidden: true}, doc.ForReader().Content["zh"]["custom-example"])
	_, _, err = svc.Read(ctx, id, false)
	require.Error(t, err)
	_, _, err = svc.Read(ctx, id, true)
	require.NoError(t, err)
}
