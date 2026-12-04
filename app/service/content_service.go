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

type UpsertQuestionRequest struct {
	ID      string   `json:"id" validate:"required"`
	Text    string   `json:"text" validate:"required"`
	Options []string `json:"options" validate:"required,min=2,dive,required"`
	Answer  int      `json:"answer" validate:"min=0"`
}

type UpsertQuizRequest struct {
	Slug      string                  `json:"slug" validate:"required"`
	Title     string                  `json:"title" validate:"required"`
	Questions []UpsertQuestionRequest `json:"questions" validate:"required,min=1,dive"`
}

type UpsertContentRequest struct {
	Title    string              `json:"title" validate:"required,min=3,max=150"`
	Chapters []model.Chapter     `json:"chapters" validate:"required,min=1,dive"`
	Quizzes  []UpsertQuizRequest `json:"quizzes" validate:"omitempty,dive"`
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

	// Konversi DTO request -> model domain.
	// DTO terpisah diperlukan agar field `answer` (int) pada question terbaca
	// dengan benar oleh BodyParser (bukan menggunakan model.Quiz/Question langsung).
	quizzes := make([]model.Quiz, 0, len(req.Quizzes))
	for _, qz := range req.Quizzes {
		questions := make([]model.Question, 0, len(qz.Questions))
		for _, qs := range qz.Questions {
			questions = append(questions, model.Question{
				ID:      qs.ID,
				Text:    qs.Text,
				Options: qs.Options,
				Answer:  qs.Answer,
			})
		}
		quizzes = append(quizzes, model.Quiz{
			Slug:      qz.Slug,
			Title:     qz.Title,
			Questions: questions,
		})
	}

	// Validasi semantik kuis (mis. answer harus berada dalam range options,
	// slug kuis tidak boleh duplikat, dll). Diletakkan setelah konversi
	// sehingga nilai `Answer` yang sudah tervalidasi tipe-nya bisa dipakai.
	if fieldErrs := ValidateModuleQuizzes(quizzes); fieldErrs != nil {
		return helper.Validation(fieldErrs)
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
		Quizzes:  quizzes,
	}

	saved, err := s.contentRepo.Upsert(ctx, content)
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, fiber.StatusOK, "OK", "konten modul berhasil disimpan", saved)
}