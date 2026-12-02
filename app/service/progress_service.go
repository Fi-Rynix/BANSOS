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

func (s *ProgressService) lessonSlugs(ctx context.Context, moduleID int) ([]string, error) {
	content, err := s.content.GetByModuleID(ctx, moduleID)
	if errors.Is(err, repository.ErrContentNotFound) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ModuleLessonSlugs(content), nil
}

func (s *ProgressService) summary(ctx context.Context, userID, moduleID int, moduleTitle string) (model.ProgressSummary, error) {
	slugs, err := s.lessonSlugs(ctx, moduleID)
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

	result := SummarizeProgress(p, slugs)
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
	slugs, err := s.lessonSlugs(ctx, moduleID)
	if err != nil {
		return progressError(err)
	}
	if err := CheckLessonExists(req.LessonSlug, slugs); err != nil {
		return err
	}

	stored, err := s.progress.CompleteLesson(ctx, user.UserID, moduleID, req.LessonSlug)
	if err != nil {
		return helper.Internal(err)
	}
	result := SummarizeProgress(*stored, slugs)
	result.ModuleTitle = module.Title
	return helper.Success(c, fiber.StatusOK, "OK", "lesson ditandai selesai", result)
}
