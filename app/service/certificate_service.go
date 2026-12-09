package service

import (
	"context"
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
	"bansos-backend/helper"
)

type TransactionRunner interface {
	WithTx(ctx context.Context, fn func(tx repository.DBTX) error) error
}

type CertificateService struct {
	db           repository.DBTX
	tx           TransactionRunner
	certRepo     repository.CertificateRepository
	claimRepo    repository.ClaimRepository
	batchRepo    repository.BatchRepository
	moduleRepo   repository.ModuleRepository
	userRepo     repository.UserRepository
	progressRepo repository.ProgressRepository
	contentRepo  repository.ContentRepository
	outboxRepo   repository.OutboxRepository
}

type CertificateServiceDependencies struct {
	DB           repository.DBTX
	Tx           TransactionRunner
	CertRepo     repository.CertificateRepository
	ClaimRepo    repository.ClaimRepository
	BatchRepo    repository.BatchRepository
	ModuleRepo   repository.ModuleRepository
	UserRepo     repository.UserRepository
	ProgressRepo repository.ProgressRepository
	ContentRepo  repository.ContentRepository
	OutboxRepo   repository.OutboxRepository
}

func NewCertificateServiceWithDependencies(deps CertificateServiceDependencies) *CertificateService {
	return &CertificateService{
		db:           deps.DB,
		tx:           deps.Tx,
		certRepo:     deps.CertRepo,
		claimRepo:    deps.ClaimRepo,
		batchRepo:    deps.BatchRepo,
		moduleRepo:   deps.ModuleRepo,
		userRepo:     deps.UserRepo,
		progressRepo: deps.ProgressRepo,
		contentRepo:  deps.ContentRepo,
		outboxRepo:   deps.OutboxRepo,
	}
}

func NewCertificateService(
	pool *pgxpool.Pool,
	certRepo repository.CertificateRepository,
	claimRepo repository.ClaimRepository,
	batchRepo repository.BatchRepository,
	moduleRepo repository.ModuleRepository,
	userRepo repository.UserRepository,
	progressRepo repository.ProgressRepository,
	contentRepo repository.ContentRepository,
	outboxRepo repository.OutboxRepository,
) *CertificateService {
	var tx TransactionRunner
	if pool != nil {
		tx = repository.NewTxManager(pool)
	}
	return NewCertificateServiceWithDependencies(CertificateServiceDependencies{
		DB:           pool,
		Tx:           tx,
		CertRepo:     certRepo,
		ClaimRepo:    claimRepo,
		BatchRepo:    batchRepo,
		ModuleRepo:   moduleRepo,
		UserRepo:     userRepo,
		ProgressRepo: progressRepo,
		ContentRepo:  contentRepo,
		OutboxRepo:   outboxRepo,
	})
}

// IssueCertificate godoc
// @Summary Menerbitkan sertifikat (Pengelola)
// @Description Memvalidasi klaim dan progres, lalu menerbitkan serial unik. Memicu event email ke outbox.
// @Tags certificates
// @Accept json
// @Produce json
// @Param body body model.CertificateIssueRequest true "ID Klaim yang disetujui"
// @Success 201 {object} model.WebResponse{data=model.Certificate}
// @Failure 404 {object} model.ErrorResponse
// @Failure 409 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /certificates [post]
func (s *CertificateService) Issue(c *fiber.Ctx) error {
	var req model.CertificateIssueRequest
	if err := c.BodyParser(&req); err != nil {
		return helper.BadRequest("body JSON tidak valid")
	}
	if fields := helper.ValidateStruct(req); fields != nil {
		return helper.Validation(fields)
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	var cert *model.Certificate
	err := s.tx.WithTx(ctx, func(tx repository.DBTX) error {
		claim, err := s.claimRepo.FindByIDForUpdate(ctx, tx, req.ClaimID)
		if err != nil {
			return err
		}

		batch, err := s.batchRepo.FindByID(ctx, tx, claim.BatchID)
		if err != nil {
			return err
		}

		mod, err := s.moduleRepo.FindByIDForShare(ctx, tx, batch.ModuleID)
		if err != nil {
			return err
		}

		progress, err := s.progressRepo.Get(ctx, claim.UserID, mod.ID)
		if err != nil && !errors.Is(err, repository.ErrProgressNotFound) {
			return err
		}
		if progress == nil {
			progress = &model.Progress{}
		}

		content, err := s.contentRepo.GetByModuleID(ctx, mod.ID)
		if err != nil && !errors.Is(err, repository.ErrContentNotFound) {
			return err
		}
		var lessons, quizzes []string
		if content != nil {
			lessons = ModuleLessonSlugs(content)
			quizzes = ModuleQuizSlugs(content)
		}

		if err := ValidateCertificateEligibility(claim, progress, lessons, quizzes); err != nil {
			return err
		}

		serial, err := GenerateSerial(mod.Code)
		if err != nil {
			return err
		}

		cert, err = s.certRepo.Create(ctx, tx, model.Certificate{
			Serial:   serial,
			UserID:   claim.UserID,
			ModuleID: mod.ID,
			ClaimID:  claim.ID,
		})
		if err != nil {
			return err
		}

		event := model.CertificateEvent{
			UserID:     claim.UserID,
			Serial:     serial,
			ModuleName: mod.Title,
		}
		return s.outboxRepo.WithTx(tx).Insert(ctx, model.EventCertificateIssued, event)
	})

	if errors.Is(err, repository.ErrClaimNotFound) {
		return helper.NotFound("klaim tidak ditemukan")
	}
	if errors.Is(err, repository.ErrBatchNotFound) {
		return helper.NotFound("batch tidak ditemukan")
	}
	if errors.Is(err, repository.ErrModuleNotFound) {
		return helper.NotFound("modul tidak ditemukan")
	}
	if errors.Is(err, repository.ErrCertificateExists) {
		return helper.Conflict("sertifikat untuk klaim ini sudah pernah diterbitkan")
	}
	var appErr *helper.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Created(c, "sertifikat berhasil diterbitkan", cert, "/api/v1/certificates/"+strconv.Itoa(cert.ID))
}

// RevokeCertificate godoc
// @Summary Mencabut sertifikat (Pengelola)
// @Description Mengubah status sertifikat menjadi revoked.
// @Tags certificates
// @Produce json
// @Param id path int true "ID Sertifikat"
// @Success 200 {object} model.WebResponse{data=model.Certificate}
// @Failure 404 {object} model.ErrorResponse
// @Failure 409 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /certificates/{id}/revoke [patch]
func (s *CertificateService) Revoke(c *fiber.Ctx) error {
	id, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id sertifikat tidak valid")
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	var cert *model.Certificate
	err := s.tx.WithTx(ctx, func(tx repository.DBTX) error {
		var err error
		cert, err = s.certRepo.FindByIDForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if cert.Status == "revoked" {
			return helper.Conflict("sertifikat sudah dicabut")
		}

		cert, err = s.certRepo.UpdateStatus(ctx, tx, id, "revoked")
		if err != nil {
			return err
		}

		var moduleName string
		mod, modErr := s.moduleRepo.FindByID(ctx, tx, cert.ModuleID)
		if modErr != nil && !errors.Is(modErr, repository.ErrModuleNotFound) {
			return modErr
		}
		if mod != nil {
			moduleName = mod.Title
		}

		event := model.CertificateEvent{
			UserID:     cert.UserID,
			Serial:     cert.Serial,
			ModuleName: moduleName,
		}
		return s.outboxRepo.WithTx(tx).Insert(ctx, model.EventCertificateRevoked, event)
	})

	if errors.Is(err, repository.ErrCertificateNotFound) {
		return helper.NotFound("sertifikat tidak ditemukan")
	}
	var appErr *helper.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, fiber.StatusOK, "OK", "sertifikat berhasil dicabut", cert)
}

// VerifyCertificate godoc
// @Summary Verifikasi sertifikat publik
// @Description Endpoint publik tanpa login untuk mengecek keaslian serial.
// @Tags certificates
// @Produce json
// @Param serial path string true "Nomor Serial Sertifikat"
// @Success 200 {object} model.WebResponse{data=model.CertificateResponse}
// @Failure 404 {object} model.ErrorResponse
// @Router /certificates/verify/{serial} [get]
func (s *CertificateService) Verify(c *fiber.Ctx) error {
	serial := c.Params("serial")
	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	cert, err := s.certRepo.FindBySerial(ctx, s.db, serial)
	if errors.Is(err, repository.ErrCertificateNotFound) {
		return helper.NotFound("sertifikat tidak ditemukan")
	}
	if err != nil {
		return helper.Internal(err)
	}

	user, _ := s.userRepo.FindByID(ctx, s.db, cert.UserID)
	mod, _ := s.moduleRepo.FindByID(ctx, s.db, cert.ModuleID)

	resp := model.CertificateResponse{
		Serial: cert.Serial,
		Status: cert.Status,
	}
	if user != nil {
		resp.UserName = user.Name
	}
	if mod != nil {
		resp.Module = mod.Title
	}
	if cert.IssuedAt != nil {
		resp.IssuedAt = cert.IssuedAt.Format("2006-01-02")
	}

	return helper.Success(c, fiber.StatusOK, "OK", "verifikasi sertifikat", resp)
}

// MyCertificates godoc
// @Summary Daftar sertifikat peserta
// @Description Melihat semua sertifikat yang dimiliki user yang sedang login.
// @Tags certificates
// @Produce json
// @Success 200 {object} model.WebResponse{data=[]model.Certificate}
// @Security BearerAuth
// @Router /certificates/mine [get]
func (s *CertificateService) Mine(c *fiber.Ctx) error {
	user, ok := helper.CurrentUser(c)
	if !ok {
		return helper.Unauthorized("belum terautentikasi")
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	certs, err := s.certRepo.FindByUserID(ctx, s.db, user.UserID)
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, fiber.StatusOK, "OK", "daftar sertifikat", certs)
}
