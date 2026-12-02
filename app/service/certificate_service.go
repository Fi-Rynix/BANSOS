package service

import (
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
	"bansos-backend/helper"
)

type CertificateService struct {
	pool         *pgxpool.Pool
	tx           *repository.TxManager
	certRepo     repository.CertificateRepository
	claimRepo    repository.ClaimRepository
	moduleRepo   repository.ModuleRepository
	userRepo     repository.UserRepository
	progressRepo repository.ProgressRepository
	contentRepo  repository.ContentRepository
	outboxRepo   repository.OutboxRepository
}

func NewCertificateService(
	pool *pgxpool.Pool,
	certRepo repository.CertificateRepository,
	claimRepo repository.ClaimRepository,
	moduleRepo repository.ModuleRepository,
	userRepo repository.UserRepository,
	progressRepo repository.ProgressRepository,
	contentRepo repository.ContentRepository,
	outboxRepo repository.OutboxRepository,
) *CertificateService {
	return &CertificateService{
		pool:         pool,
		tx:           repository.NewTxManager(pool),
		certRepo:     certRepo,
		claimRepo:    claimRepo,
		moduleRepo:   moduleRepo,
		userRepo:     userRepo,
		progressRepo: progressRepo,
		contentRepo:  contentRepo,
		outboxRepo:   outboxRepo,
	}
}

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

		batch, err := s.moduleRepo.FindByIDForShare(ctx, tx, claim.BatchID)
		if err != nil {
			return err
		}

		progress, _ := s.progressRepo.Get(ctx, claim.UserID, batch.ID)
		if progress == nil {
			progress = &model.Progress{}
		}

		content, _ := s.contentRepo.GetByModuleID(ctx, batch.ID)
		var lessons []string
		if content != nil {
			lessons = ModuleLessonSlugs(content)
		}

		if err := ValidateCertificateEligibility(claim, progress, lessons); err != nil {
			return err
		}

		serial, err := GenerateSerial(batch.Code)
		if err != nil {
			return err
		}

		cert, err = s.certRepo.Create(ctx, tx, model.Certificate{
			Serial:   serial,
			UserID:   claim.UserID,
			ModuleID: batch.ID,
			ClaimID:  claim.ID,
		})
		if err != nil {
			return err
		}

		event := model.CertificateEvent{
			UserID:     claim.UserID,
			Serial:     serial,
			ModuleName: batch.Title,
		}
		return s.outboxRepo.WithTx(tx).Insert(ctx, model.EventCertificateIssued, event)
	})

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

		event := model.CertificateEvent{
			UserID: cert.UserID,
			Serial: cert.Serial,
		}
		return s.outboxRepo.WithTx(tx).Insert(ctx, model.EventCertificateRevoked, event)
	})

	var appErr *helper.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, fiber.StatusOK, "OK", "sertifikat berhasil dicabut", cert)
}

func (s *CertificateService) Verify(c *fiber.Ctx) error {
	serial := c.Params("serial")
	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	cert, err := s.certRepo.FindBySerial(ctx, s.pool, serial)
	if errors.Is(err, repository.ErrCertificateNotFound) {
		return helper.NotFound("sertifikat tidak ditemukan")
	}
	if err != nil {
		return helper.Internal(err)
	}

	user, _ := s.userRepo.FindByID(ctx, s.pool, cert.UserID)
	mod, _ := s.moduleRepo.FindByID(ctx, s.pool, cert.ModuleID)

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

func (s *CertificateService) Mine(c *fiber.Ctx) error {
	user, ok := helper.CurrentUser(c)
	if !ok {
		return helper.Unauthorized("belum terautentikasi")
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	certs, err := s.certRepo.FindByUserID(ctx, s.pool, user.UserID)
	if err != nil {
		return helper.Internal(err)
	}

	return helper.Success(c, fiber.StatusOK, "OK", "daftar sertifikat", certs)
}