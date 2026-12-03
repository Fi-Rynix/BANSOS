package service

import (
	"errors"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
	"bansos-backend/helper"
)

type ContentService struct {
	pool        *pgxpool.Pool
	contentRepo repository.ContentRepository
	moduleRepo  repository.ModuleRepository
	perms       PermissionChecker
}

func NewContentService(
	pool *pgxpool.Pool,
	contentRepo repository.ContentRepository,
	moduleRepo repository.ModuleRepository,
	perms PermissionChecker,
) *ContentService {
	return &ContentService{
		pool:        pool,
		contentRepo: contentRepo,
		moduleRepo:  moduleRepo,
		perms:       perms,
	}
}

// GetContent godoc
// @Summary Mendapatkan konten modul
// @Description Mengambil konten berdasarkan ID modul. Modul nonaktif hanya bisa diakses pemegang content:manage.
// @Tags contents
// @Produce json
// @Param id path int true "ID modul"
// @Success 200 {object} model.WebResponse{data=model.ModuleContent}
// @Failure 404 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /modules/{id}/content [get]
func (s *ContentService) Get(c *fiber.Ctx) error {
	id, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id modul tidak valid")
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	mod, err := s.moduleRepo.FindByID(ctx, s.pool, id)
	if errors.Is(err, repository.ErrModuleNotFound) {
		return helper.NotFound("modul tidak ditemukan")
	}
	if err != nil {
		return helper.Internal(err)
	}

	if !mod.IsActive {
		user, ok := helper.CurrentUser(c)
		if !ok || s.perms == nil || !s.perms.Can(user.Role, "content:manage") {
			return helper.NotFound("modul tidak ditemukan")
		}
	}

	content, err := s.contentRepo.GetByModuleID(ctx, id)
	if errors.Is(err, repository.ErrContentNotFound) {
		return helper.NotFound("konten modul belum tersedia")
	}
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, fiber.StatusOK, "OK", "konten modul", content)
}

type UpsertContentRequest struct {
	Title    string          `json:"title" validate:"required,min=3,max=150"`
	Chapters []model.Chapter `json:"chapters" validate:"required,min=1,dive"`
}

// duplicateLessonSlug mengembalikan slug pertama yang muncul lebih dari sekali,
// karena progres menghitung persen dan status selesai berdasarkan slug.
func duplicateLessonSlug(chapters []model.Chapter) string {
	seen := make(map[string]struct{})
	for _, ch := range chapters {
		for _, lesson := range ch.Lessons {
			slug := strings.TrimSpace(lesson.Slug)
			if slug == "" {
				continue
			}
			if _, ok := seen[slug]; ok {
				return slug
			}
			seen[slug] = struct{}{}
		}
	}
	return ""
}

// UpsertContent godoc
// @Summary Menyimpan konten modul
// @Description Membuat atau memperbarui konten modul di MongoDB.
// @Tags contents
// @Accept json
// @Produce json
// @Param id path int true "ID modul"
// @Param body body UpsertContentRequest true "Konten modul"
// @Success 200 {object} model.WebResponse{data=model.ModuleContent}
// @Failure 403 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /modules/{id}/content [put]
func (s *ContentService) Upsert(c *fiber.Ctx) error {
	id, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id modul tidak valid")
	}

	var req UpsertContentRequest
	if err := c.BodyParser(&req); err != nil {
		return helper.BadRequest("body JSON tidak valid")
	}

	req.Title = strings.TrimSpace(req.Title)
	if fields := helper.ValidateStruct(req); fields != nil {
		return helper.Validation(fields)
	}
	if dup := duplicateLessonSlug(req.Chapters); dup != "" {
		return helper.Validation(map[string]string{"chapters": "slug lesson ganda: " + dup})
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	if _, err := s.moduleRepo.FindByID(ctx, s.pool, id); err != nil {
		if errors.Is(err, repository.ErrModuleNotFound) {
			return helper.NotFound("modul tidak ditemukan")
		}
		return helper.Internal(err)
	}

	content := model.ModuleContent{
		ModuleID: id,
		Title:    req.Title,
		Chapters: req.Chapters,
	}

	saved, err := s.contentRepo.Upsert(ctx, content)
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, fiber.StatusOK, "OK", "konten modul berhasil disimpan", saved)
}