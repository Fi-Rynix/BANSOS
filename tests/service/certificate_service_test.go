package service_test

import (
	servicepkg "bansos-backend/app/service"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
	"bansos-backend/helper"
)

// newTestApp mengembalikan Fiber app dengan ErrorHandler kustom
// agar *helper.AppError (mis. helper.NotFound) dipetakan ke status HTTP
// yang benar (404), BUKAN jatuh ke default 500 milik Fiber.
func newTestApp() *fiber.App {
	return fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			var appErr *helper.AppError
			if errors.As(err, &appErr) {
				return c.Status(appErr.Status).JSON(fiber.Map{
					"code":    appErr.Code,
					"message": appErr.Message,
					"fields":  appErr.Fields,
				})
			}

			var fiberErr *fiber.Error
			if errors.As(err, &fiberErr) {
				return c.Status(fiberErr.Code).JSON(fiber.Map{
					"message": fiberErr.Message,
				})
			}

			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"code":    helper.CodeInternal,
				"message": "terjadi kesalahan pada server",
			})
		},
	})
}

type stubTxRunner struct{}

func (s *stubTxRunner) WithTx(ctx context.Context, fn func(tx repository.DBTX) error) error {
	return fn(nil)
}

type stubCertRepo struct {
	repository.CertificateRepository
	createFn         func(ctx context.Context, db repository.DBTX, cert model.Certificate) (*model.Certificate, error)
	findByIDUpdateFn func(ctx context.Context, db repository.DBTX, id int) (*model.Certificate, error)
	findBySerialFn   func(ctx context.Context, db repository.DBTX, serial string) (*model.Certificate, error)
	updateStatusFn   func(ctx context.Context, db repository.DBTX, id int, status string) (*model.Certificate, error)
	findByUserIDFn   func(ctx context.Context, db repository.DBTX, userID int) ([]model.Certificate, error)
}

func (m *stubCertRepo) Create(ctx context.Context, db repository.DBTX, cert model.Certificate) (*model.Certificate, error) {
	return m.createFn(ctx, db, cert)
}
func (m *stubCertRepo) FindByIDForUpdate(ctx context.Context, db repository.DBTX, id int) (*model.Certificate, error) {
	return m.findByIDUpdateFn(ctx, db, id)
}
func (m *stubCertRepo) FindBySerial(ctx context.Context, db repository.DBTX, serial string) (*model.Certificate, error) {
	return m.findBySerialFn(ctx, db, serial)
}
func (m *stubCertRepo) UpdateStatus(ctx context.Context, db repository.DBTX, id int, status string) (*model.Certificate, error) {
	return m.updateStatusFn(ctx, db, id, status)
}
func (m *stubCertRepo) FindByUserID(ctx context.Context, db repository.DBTX, userID int) ([]model.Certificate, error) {
	return m.findByUserIDFn(ctx, db, userID)
}

type stubClaimRepo struct {
	repository.ClaimRepository
	findByIDUpdateFn func(ctx context.Context, db repository.DBTX, id int) (*model.Claim, error)
}

func (m *stubClaimRepo) FindByIDForUpdate(ctx context.Context, db repository.DBTX, id int) (*model.Claim, error) {
	return m.findByIDUpdateFn(ctx, db, id)
}

type stubBatchRepo struct {
	repository.BatchRepository
	findByIDFn func(ctx context.Context, db repository.DBTX, id int) (*model.Batch, error)
}

func (m *stubBatchRepo) FindByID(ctx context.Context, db repository.DBTX, id int) (*model.Batch, error) {
	return m.findByIDFn(ctx, db, id)
}

type stubModuleRepo struct {
	repository.ModuleRepository
	findByIDFn         func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error)
	findByIDForShareFn func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error)
}

func (m *stubModuleRepo) FindByID(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
	return m.findByIDFn(ctx, db, id)
}
func (m *stubModuleRepo) FindByIDForShare(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
	return m.findByIDForShareFn(ctx, db, id)
}

type stubUserRepo struct {
	repository.UserRepository
	findByIDFn func(ctx context.Context, db repository.DBTX, id int) (*model.User, error)
}

func (m *stubUserRepo) FindByID(ctx context.Context, db repository.DBTX, id int) (*model.User, error) {
	return m.findByIDFn(ctx, db, id)
}

type stubProgressRepo struct {
	repository.ProgressRepository
	getFn func(ctx context.Context, userID, moduleID int) (*model.Progress, error)
}

func (m *stubProgressRepo) Get(ctx context.Context, userID, moduleID int) (*model.Progress, error) {
	return m.getFn(ctx, userID, moduleID)
}

type stubContentRepo struct {
	repository.ContentRepository
	getByModuleIDFn func(ctx context.Context, moduleID int) (*model.ModuleContent, error)
}

func (m *stubContentRepo) GetByModuleID(ctx context.Context, moduleID int) (*model.ModuleContent, error) {
	return m.getByModuleIDFn(ctx, moduleID)
}

type stubOutboxRepo struct {
	repository.OutboxRepository
	events []model.CertificateEvent
}

func (m *stubOutboxRepo) WithTx(tx repository.DBTX) repository.OutboxRepository {
	return m
}

func (m *stubOutboxRepo) Insert(ctx context.Context, eventType string, payload any) error {
	if ev, ok := payload.(model.CertificateEvent); ok {
		m.events = append(m.events, ev)
	}
	return nil
}

// ---------- TEST HTTP ----------

func TestCertificateHTTP_Issue(t *testing.T) {
	t.Run("sukses dengan batch_id berbeda dari module_id", func(t *testing.T) {
		outbox := &stubOutboxRepo{}
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			ClaimRepo: &stubClaimRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Claim, error) {
					return &model.Claim{ID: 50, UserID: 7, BatchID: 8, Status: model.ClaimApproved}, nil
				},
			},
			BatchRepo: &stubBatchRepo{
				findByIDFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Batch, error) {
					if id != 8 {
						t.Fatalf("expected batch id 8, got %d", id)
					}
					return &model.Batch{ID: 8, ModuleID: 11}, nil
				},
			},
			ModuleRepo: &stubModuleRepo{
				findByIDForShareFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
					if id != 11 {
						t.Fatalf("expected module id 11, got %d", id)
					}
					return &model.Module{ID: 11, Code: "GO-ADV", Title: "Go Lanjut"}, nil
				},
			},
			ProgressRepo: &stubProgressRepo{
				getFn: func(ctx context.Context, userID, moduleID int) (*model.Progress, error) {
					if moduleID != 11 {
						t.Fatalf("progress harus dicek ke moduleID 11, dapat %d", moduleID)
					}
					return &model.Progress{CompletedLessons: []string{"l1", "l2"}}, nil
				},
			},
			ContentRepo: &stubContentRepo{
				getByModuleIDFn: func(ctx context.Context, moduleID int) (*model.ModuleContent, error) {
					if moduleID != 11 {
						t.Fatalf("content harus dicek ke moduleID 11, dapat %d", moduleID)
					}
					return &model.ModuleContent{
						Chapters: []model.Chapter{
							{Title: "Bab 1", Lessons: []model.Lesson{
								{Slug: "l1", Title: "Pelajaran 1"},
								{Slug: "l2", Title: "Pelajaran 2"},
							}},
						},
					}, nil
				},
			},
			CertRepo: &stubCertRepo{
				createFn: func(ctx context.Context, db repository.DBTX, cert model.Certificate) (*model.Certificate, error) {
					if cert.ModuleID != 11 {
						t.Fatalf("expected cert.ModuleID 11, got %d", cert.ModuleID)
					}
					cert.ID = 101
					return &cert, nil
				},
			},
			OutboxRepo: outbox,
		})

		app := newTestApp()
		app.Post("/certificates", svc.Issue)

		body, _ := json.Marshal(map[string]int{"claim_id": 50})
		req := httptest.NewRequest(http.MethodPost, "/certificates", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201, got %d", resp.StatusCode)
		}
		if len(outbox.events) != 1 || outbox.events[0].ModuleName != "Go Lanjut" {
			t.Fatalf("outbox event tidak sesuai: %+v", outbox.events)
		}
	})

	t.Run("claim tidak ditemukan mengembalikan 404", func(t *testing.T) {
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			ClaimRepo: &stubClaimRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Claim, error) {
					return nil, repository.ErrClaimNotFound
				},
			},
		})

		app := newTestApp()
		app.Post("/certificates", svc.Issue)

		body, _ := json.Marshal(map[string]int{"claim_id": 999999})
		req := httptest.NewRequest(http.MethodPost, "/certificates", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", resp.StatusCode)
		}
	})

	t.Run("error mongo mengembalikan 500 bukan 409", func(t *testing.T) {
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			ClaimRepo: &stubClaimRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Claim, error) {
					return &model.Claim{ID: 50, UserID: 7, BatchID: 8, Status: model.ClaimApproved}, nil
				},
			},
			BatchRepo: &stubBatchRepo{
				findByIDFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Batch, error) {
					return &model.Batch{ID: 8, ModuleID: 11}, nil
				},
			},
			ModuleRepo: &stubModuleRepo{
				findByIDForShareFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
					return &model.Module{ID: 11, Code: "GO-ADV", Title: "Go Lanjut"}, nil
				},
			},
			ProgressRepo: &stubProgressRepo{
				getFn: func(ctx context.Context, userID, moduleID int) (*model.Progress, error) {
					return nil, errors.New("mongo connection timeout")
				},
			},
		})

		app := newTestApp()
		app.Post("/certificates", svc.Issue)

		body, _ := json.Marshal(map[string]int{"claim_id": 50})
		req := httptest.NewRequest(http.MethodPost, "/certificates", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d", resp.StatusCode)
		}
	})

	t.Run("gagal 409 jika modul punya kuis dan peserta belum lulus", func(t *testing.T) {
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			ClaimRepo: &stubClaimRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Claim, error) {
					return &model.Claim{ID: 50, UserID: 7, BatchID: 8, Status: model.ClaimApproved}, nil
				},
			},
			BatchRepo: &stubBatchRepo{
				findByIDFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Batch, error) {
					return &model.Batch{ID: 8, ModuleID: 11}, nil
				},
			},
			ModuleRepo: &stubModuleRepo{
				findByIDForShareFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
					return &model.Module{ID: 11, Code: "GO-ADV", Title: "Go Lanjut"}, nil
				},
			},
			ProgressRepo: &stubProgressRepo{
				getFn: func(ctx context.Context, userID, moduleID int) (*model.Progress, error) {
					return &model.Progress{
						CompletedLessons: []string{"l1"},
						QuizScores:       map[string]int{"kuis-akhir": 70},
					}, nil
				},
			},
			ContentRepo: &stubContentRepo{
				getByModuleIDFn: func(ctx context.Context, moduleID int) (*model.ModuleContent, error) {
					return &model.ModuleContent{
						Chapters: []model.Chapter{
							{Title: "Bab 1", Lessons: []model.Lesson{{Slug: "l1", Title: "Pelajaran 1"}}},
						},
						Quizzes: []model.Quiz{
							{Slug: "kuis-akhir", Title: "Kuis Akhir"},
						},
					}, nil
				},
			},
		})

		app := newTestApp()
		app.Post("/certificates", svc.Issue)

		body, _ := json.Marshal(map[string]int{"claim_id": 50})
		req := httptest.NewRequest(http.MethodPost, "/certificates", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("expected 409, got %d", resp.StatusCode)
		}
	})
}

func TestCertificateHTTP_RevokeAndVerify(t *testing.T) {
	t.Run("revoke sukses mengisi ModuleName di outbox", func(t *testing.T) {
		outbox := &stubOutboxRepo{}
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			CertRepo: &stubCertRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Certificate, error) {
					return &model.Certificate{ID: 1, Serial: "BANSOS-GO-2026-ABCD1234", UserID: 7, ModuleID: 11, Status: "issued"}, nil
				},
				updateStatusFn: func(ctx context.Context, db repository.DBTX, id int, status string) (*model.Certificate, error) {
					return &model.Certificate{ID: 1, Serial: "BANSOS-GO-2026-ABCD1234", UserID: 7, ModuleID: 11, Status: status}, nil
				},
			},
			ModuleRepo: &stubModuleRepo{
				findByIDFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
					return &model.Module{ID: 11, Title: "Go Lanjut"}, nil
				},
			},
			OutboxRepo: outbox,
		})

		app := newTestApp()
		app.Patch("/certificates/:id/revoke", svc.Revoke)

		req := httptest.NewRequest(http.MethodPatch, "/certificates/1/revoke", nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		if len(outbox.events) != 1 || outbox.events[0].ModuleName != "Go Lanjut" {
			t.Fatalf("expected ModuleName 'Go Lanjut' di event revoke, got %+v", outbox.events)
		}
	})

	t.Run("revoke id tidak ditemukan mengembalikan 404", func(t *testing.T) {
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			CertRepo: &stubCertRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Certificate, error) {
					return nil, repository.ErrCertificateNotFound
				},
			},
		})

		app := newTestApp()
		app.Patch("/certificates/:id/revoke", svc.Revoke)

		req := httptest.NewRequest(http.MethodPatch, "/certificates/999999/revoke", nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", resp.StatusCode)
		}
	})

	t.Run("verify serial valid 200 dan tidak ditemukan 404", func(t *testing.T) {
		now := time.Now()
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			CertRepo: &stubCertRepo{
				findBySerialFn: func(ctx context.Context, db repository.DBTX, serial string) (*model.Certificate, error) {
					if serial == "BANSOS-GO-2026-VALID111" {
						return &model.Certificate{Serial: serial, UserID: 7, ModuleID: 11, Status: "issued", IssuedAt: &now}, nil
					}
					return nil, repository.ErrCertificateNotFound
				},
			},
			UserRepo: &stubUserRepo{
				findByIDFn: func(ctx context.Context, db repository.DBTX, id int) (*model.User, error) {
					return &model.User{ID: 7, Name: "Valen"}, nil
				},
			},
			ModuleRepo: &stubModuleRepo{
				findByIDFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
					return &model.Module{ID: 11, Title: "Go Lanjut"}, nil
				},
			},
		})

		app := newTestApp()
		app.Get("/certificates/verify/:serial", svc.Verify)

		respOK, err := app.Test(httptest.NewRequest(http.MethodGet, "/certificates/verify/BANSOS-GO-2026-VALID111", nil))
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if respOK.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", respOK.StatusCode)
		}

		resp404, err := app.Test(httptest.NewRequest(http.MethodGet, "/certificates/verify/TIDAK-ADA", nil))
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp404.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", resp404.StatusCode)
		}
	})
}

func TestCertificateHTTP_IssueMissingProgressOrContent(t *testing.T) {
	newSvc := func(progressErr, contentErr error) *servicepkg.CertificateService {
		return servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			ClaimRepo: &stubClaimRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Claim, error) {
					return &model.Claim{ID: 50, UserID: 7, BatchID: 8, Status: model.ClaimApproved}, nil
				},
			},
			BatchRepo: &stubBatchRepo{
				findByIDFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Batch, error) {
					return &model.Batch{ID: 8, ModuleID: 11}, nil
				},
			},
			ModuleRepo: &stubModuleRepo{
				findByIDForShareFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
					return &model.Module{ID: 11, Code: "GO-ADV", Title: "Go Lanjut"}, nil
				},
			},
			ProgressRepo: &stubProgressRepo{
				getFn: func(ctx context.Context, userID, moduleID int) (*model.Progress, error) {
					if progressErr != nil {
						return nil, progressErr
					}
					return &model.Progress{CompletedLessons: []string{"l1"}}, nil
				},
			},
			ContentRepo: &stubContentRepo{
				getByModuleIDFn: func(ctx context.Context, moduleID int) (*model.ModuleContent, error) {
					if contentErr != nil {
						return nil, contentErr
					}
					return &model.ModuleContent{Chapters: []model.Chapter{
						{Title: "Bab 1", Lessons: []model.Lesson{{Slug: "l1", Title: "Pelajaran 1"}}},
					}}, nil
				},
			},
		})
	}

	tests := []struct {
		name        string
		progressErr error
		contentErr  error
	}{
		{name: "peserta belum punya progres", progressErr: repository.ErrProgressNotFound},
		{name: "modul belum punya konten", contentErr: repository.ErrContentNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newTestApp()
			app.Post("/certificates", newSvc(tt.progressErr, tt.contentErr).Issue)

			body, _ := json.Marshal(map[string]int{"claim_id": 50})
			req := httptest.NewRequest(http.MethodPost, "/certificates", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("app.Test error: %v", err)
			}
			if resp.StatusCode != http.StatusConflict {
				t.Fatalf("expected 409, got %d", resp.StatusCode)
			}
		})
	}
}

func TestCertificateHTTP_ConflictAndValidation(t *testing.T) {
	t.Run("issue mengembalikan 409 jika sertifikat klaim sudah ada", func(t *testing.T) {
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			ClaimRepo: &stubClaimRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Claim, error) {
					return &model.Claim{ID: 50, UserID: 7, BatchID: 8, Status: model.ClaimApproved}, nil
				},
			},
			BatchRepo: &stubBatchRepo{
				findByIDFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Batch, error) {
					return &model.Batch{ID: 8, ModuleID: 11}, nil
				},
			},
			ModuleRepo: &stubModuleRepo{
				findByIDForShareFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Module, error) {
					return &model.Module{ID: 11, Code: "GO-ADV", Title: "Go Lanjut"}, nil
				},
			},
			ProgressRepo: &stubProgressRepo{
				getFn: func(ctx context.Context, userID, moduleID int) (*model.Progress, error) {
					return &model.Progress{CompletedLessons: []string{"l1"}}, nil
				},
			},
			ContentRepo: &stubContentRepo{
				getByModuleIDFn: func(ctx context.Context, moduleID int) (*model.ModuleContent, error) {
					return &model.ModuleContent{
						Chapters: []model.Chapter{{Title: "Bab 1", Lessons: []model.Lesson{{Slug: "l1", Title: "L1"}}}},
					}, nil
				},
			},
			CertRepo: &stubCertRepo{
				createFn: func(ctx context.Context, db repository.DBTX, cert model.Certificate) (*model.Certificate, error) {
					return nil, repository.ErrCertificateExists
				},
			},
		})

		app := newTestApp()
		app.Post("/certificates", svc.Issue)

		body, _ := json.Marshal(map[string]int{"claim_id": 50})
		req := httptest.NewRequest(http.MethodPost, "/certificates", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("expected 409, got %d", resp.StatusCode)
		}
	})

	t.Run("issue mengembalikan 422 jika claim_id tidak valid", func(t *testing.T) {
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{})
		app := newTestApp()
		app.Post("/certificates", svc.Issue)

		body, _ := json.Marshal(map[string]int{"claim_id": 0})
		req := httptest.NewRequest(http.MethodPost, "/certificates", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d", resp.StatusCode)
		}
	})

	t.Run("revoke mengembalikan 409 jika sertifikat sudah berstatus revoked", func(t *testing.T) {
		outbox := &stubOutboxRepo{}
		svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
			Tx: &stubTxRunner{},
			CertRepo: &stubCertRepo{
				findByIDUpdateFn: func(ctx context.Context, db repository.DBTX, id int) (*model.Certificate, error) {
					return &model.Certificate{ID: 1, Serial: "BANSOS-GO-2026-ABCD1234", UserID: 7, ModuleID: 11, Status: "revoked"}, nil
				},
			},
			OutboxRepo: outbox,
		})

		app := newTestApp()
		app.Patch("/certificates/:id/revoke", svc.Revoke)

		resp, err := app.Test(httptest.NewRequest(http.MethodPatch, "/certificates/1/revoke", nil))
		if err != nil {
			t.Fatalf("app.Test error: %v", err)
		}
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("expected 409, got %d", resp.StatusCode)
		}
		if len(outbox.events) != 0 {
			t.Fatalf("tidak boleh menerbitkan event outbox saat revoke gagal: %+v", outbox.events)
		}
	})
}

func TestCertificateHTTP_Mine(t *testing.T) {
	svc := servicepkg.NewCertificateServiceWithDependencies(servicepkg.CertificateServiceDependencies{
		CertRepo: &stubCertRepo{
			findByUserIDFn: func(ctx context.Context, db repository.DBTX, userID int) ([]model.Certificate, error) {
				if userID != 7 {
					t.Fatalf("expected userID 7, got %d", userID)
				}
				return []model.Certificate{{ID: 1, Serial: "BANSOS-GO-2026-ABCD1234", UserID: 7, Status: "issued"}}, nil
			},
		},
	})

	app := newTestApp()
	app.Get("/certificates/mine", func(c *fiber.Ctx) error {
		if c.Get("X-Test-User") == "7" {
			c.Locals(helper.LocalsAuthUser, model.AuthUser{UserID: 7, Role: model.RolePeserta})
		}
		return c.Next()
	}, svc.Mine)

	unauthResp, err := app.Test(httptest.NewRequest(http.MethodGet, "/certificates/mine", nil))
	if err != nil {
		t.Fatalf("app.Test error: %v", err)
	}
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthResp.StatusCode)
	}

	req := httptest.NewRequest(http.MethodGet, "/certificates/mine", nil)
	req.Header.Set("X-Test-User", "7")
	okResp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test error: %v", err)
	}
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", okResp.StatusCode)
	}
}
