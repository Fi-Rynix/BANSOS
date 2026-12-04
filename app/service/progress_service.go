package service

import (
	"context"
	"errors"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
	"bansos-backend/helper"
)

const maxProgressModules = 100

type ProgressService struct {
	pool     *pgxpool.Pool
	claims   repository.ClaimRepository
	progress repository.ProgressRepository
	content  repository.ContentRepository
	modules  repository.ModuleRepository
}

func NewProgressService(pool *pgxpool.Pool, claims repository.ClaimRepository, progress repository.ProgressRepository, content repository.ContentRepository, modules repository.ModuleRepository) *ProgressService {
	return &ProgressService{pool: pool, claims: claims, progress: progress, content: content, modules: modules}
}

func emptyProgress(userID, moduleID int) model.Progress {
	return model.Progress{
		UserID:           userID,
		ModuleID:         moduleID,
		CompletedLessons: []string{},
		QuizScores:       map[string]int{},
	}
}

func (s *ProgressService) requireApproved(ctx context.Context, userID, moduleID int) error {
	_, err := s.claims.FindApprovedByUserAndModule(ctx, s.pool, userID, moduleID)
	if errors.Is(err, repository.ErrClaimNotFound) {
		return helper.Forbidden("kamu belum punya klaim yang disetujui di modul ini")
	}
	return err
}

// moduleContent mengembalikan nil tanpa error bila modul belum punya konten.
func (s *ProgressService) moduleContent(ctx context.Context, moduleID int) (*model.ModuleContent, error) {
	content, err := s.content.GetByModuleID(ctx, moduleID)
	if errors.Is(err, repository.ErrContentNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return content, nil
}

func (s *ProgressService) summary(ctx context.Context, userID, moduleID int, moduleTitle string) (model.ProgressSummary, error) {
	content, err := s.moduleContent(ctx, moduleID)
	if err != nil {
		return model.ProgressSummary{}, err
	}

	p := emptyProgress(userID, moduleID)
	stored, err := s.progress.Get(ctx, userID, moduleID)
	switch {
	case err == nil:
		p = *stored
	case !errors.Is(err, repository.ErrProgressNotFound):
		return model.ProgressSummary{}, err
	}

	result := SummarizeProgress(p, ModuleLessonSlugs(content), ModuleQuizSlugs(content))
	result.ModuleTitle = moduleTitle
	return result, nil
}

func progressError(err error) error {
	var appErr *helper.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return helper.Internal(err)
}

// ListProgress godoc
// @Summary Ringkasan progres semua modul (Peserta)
// @Description Ringkasan progres untuk setiap modul yang klaimnya sudah approved.
// @Tags progress
// @Produce json
// @Success 200 {object} model.WebResponse{data=[]model.ProgressSummary}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /me/progress [get]
func (s *ProgressService) List(c *fiber.Ctx) error {
	user, err := mustUser(c)
	if err != nil {
		return err
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	approved, err := s.claims.ListByUser(ctx, s.pool, model.ClaimListFilter{
		UserID: user.UserID,
		Status: model.ClaimApproved,
		Limit:  maxProgressModules,
	})
	if err != nil {
		return helper.Internal(err)
	}

	result := make([]model.ProgressSummary, 0, len(approved))
	for _, claim := range approved {
		item, err := s.summary(ctx, user.UserID, claim.ModuleID, claim.ModuleTitle)
		if err != nil {
			return progressError(err)
		}
		result = append(result, item)
	}
	return helper.Success(c, fiber.StatusOK, "OK", "progres belajar", result)
}

// GetProgress godoc
// @Summary Progres satu modul (Peserta)
// @Description Jumlah lesson selesai, persentase, dan status tamat. Hanya untuk modul dengan klaim approved.
// @Tags progress
// @Produce json
// @Param id path int true "ID modul"
// @Success 200 {object} model.WebResponse{data=model.ProgressSummary}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /me/progress/{id} [get]
func (s *ProgressService) Get(c *fiber.Ctx) error {
	user, err := mustUser(c)
	if err != nil {
		return err
	}
	moduleID, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id modul tidak valid")
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	if err := s.requireApproved(ctx, user.UserID, moduleID); err != nil {
		return progressError(err)
	}
	module, err := s.modules.FindByID(ctx, s.pool, moduleID)
	if err != nil {
		return progressError(err)
	}
	result, err := s.summary(ctx, user.UserID, moduleID, module.Title)
	if err != nil {
		return progressError(err)
	}
	return helper.Success(c, fiber.StatusOK, "OK", "progres modul", result)
}

// CompleteLesson godoc
// @Summary Menandai lesson selesai (Peserta)
// @Description Idempoten: menandai lesson yang sama berkali-kali tidak menggandakan progres. Slug harus ada di konten modul.
// @Tags progress
// @Accept json
// @Produce json
// @Param id path int true "ID modul"
// @Param body body model.CompleteLessonRequest true "Slug lesson"
// @Success 200 {object} model.WebResponse{data=model.ProgressSummary}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Failure 404 {object} model.ErrorResponse
// @Failure 422 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /me/progress/{id}/lessons [post]
func (s *ProgressService) CompleteLesson(c *fiber.Ctx) error {
	user, err := mustUser(c)
	if err != nil {
		return err
	}
	moduleID, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id modul tidak valid")
	}

	var req model.CompleteLessonRequest
	if err := c.BodyParser(&req); err != nil {
		return helper.BadRequest("body JSON tidak valid")
	}
	if fields := helper.ValidateStruct(req); fields != nil {
		return helper.Validation(fields)
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	if err := s.requireApproved(ctx, user.UserID, moduleID); err != nil {
		return progressError(err)
	}
	module, err := s.modules.FindByID(ctx, s.pool, moduleID)
	if err != nil {
		return progressError(err)
	}
	content, err := s.moduleContent(ctx, moduleID)
	if err != nil {
		return progressError(err)
	}
	slugs := ModuleLessonSlugs(content)
	if err := CheckLessonExists(req.LessonSlug, slugs); err != nil {
		return err
	}

	stored, err := s.progress.CompleteLesson(ctx, user.UserID, moduleID, req.LessonSlug)
	if err != nil {
		return helper.Internal(err)
	}
	result := SummarizeProgress(*stored, slugs, ModuleQuizSlugs(content))
	result.ModuleTitle = module.Title
	return helper.Success(c, fiber.StatusOK, "OK", "lesson ditandai selesai", result)
}

// SubmitQuiz godoc
// @Summary Mengerjakan kuis modul (Peserta)
// @Description Jawaban dinilai di server dengan kunci jawaban dari konten modul. Skor 0 sampai 100, lulus bila skor minimal 75. Boleh diulang; yang disimpan skor terbaik. Pertanyaan yang tidak dijawab dihitung salah.
// @Tags progress
// @Accept json
// @Produce json
// @Param id path int true "ID modul"
// @Param body body model.SubmitQuizRequest true "Slug kuis dan jawaban (ID pertanyaan ke index opsi)"
// @Success 200 {object} model.WebResponse{data=model.QuizResult}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Failure 404 {object} model.ErrorResponse
// @Failure 422 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /me/progress/{id}/quizzes [post]
func (s *ProgressService) SubmitQuiz(c *fiber.Ctx) error {
	user, err := mustUser(c)
	if err != nil {
		return err
	}
	moduleID, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id modul tidak valid")
	}

	var req model.SubmitQuizRequest
	if err := c.BodyParser(&req); err != nil {
		return helper.BadRequest("body JSON tidak valid")
	}
	if fields := helper.ValidateStruct(req); fields != nil {
		return helper.Validation(fields)
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	if err := s.requireApproved(ctx, user.UserID, moduleID); err != nil {
		return progressError(err)
	}
	module, err := s.modules.FindByID(ctx, s.pool, moduleID)
	if err != nil {
		return progressError(err)
	}
	content, err := s.moduleContent(ctx, moduleID)
	if err != nil {
		return progressError(err)
	}
	quiz, found := FindQuizBySlug(content, req.QuizSlug)
	if !found {
		return helper.NotFound("kuis tidak ditemukan di modul ini")
	}
	if fields := CheckQuizAnswers(*quiz, req.Answers); fields != nil {
		return helper.Validation(fields)
	}

	score := CalculateQuizScore(*quiz, req.Answers)
	stored, err := s.progress.SaveQuizScore(ctx, user.UserID, moduleID, quiz.Slug, score)
	if err != nil {
		return helper.Internal(err)
	}

	summary := SummarizeProgress(*stored, ModuleLessonSlugs(content), ModuleQuizSlugs(content))
	summary.ModuleTitle = module.Title
	best := stored.QuizScores[quiz.Slug]
	result := model.QuizResult{
		QuizSlug:     quiz.Slug,
		Score:        score,
		BestScore:    best,
		PassingScore: PassingQuizScore,
		QuizPassed:   IsQuizPassed(best),
		Progress:     summary,
	}
	return helper.Success(c, fiber.StatusOK, "OK", "kuis dinilai", result)
}
