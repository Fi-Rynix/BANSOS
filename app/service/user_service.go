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

type UserService struct {
	pool   *pgxpool.Pool
	tx     *repository.TxManager
	users  repository.UserRepository
	tokens repository.TokenRepository
}

func NewUserService(pool *pgxpool.Pool, users repository.UserRepository, tokens repository.TokenRepository) *UserService {
	return &UserService{
		pool:   pool,
		tx:     repository.NewTxManager(pool),
		users:  users,
		tokens: tokens,
	}
}

func userError(err error) error {
	var appErr *helper.AppError
	switch {
	case errors.As(err, &appErr):
		return appErr
	case errors.Is(err, repository.ErrUserNotFound):
		return helper.NotFound("pengguna tidak ditemukan")
	}
	return helper.Internal(err)
}

// ListUsers godoc
// @Summary Daftar pengguna (Admin)
// @Description Daftar seluruh pengguna dengan filter role dan pencarian nama atau email, memakai cursor pagination.
// @Tags users
// @Produce json
// @Param role query string false "Filter role" Enums(admin, pengelola, peserta)
// @Param search query string false "Cari nama atau email"
// @Param limit query int false "Jumlah baris, 1 sampai 100"
// @Param cursor query string false "Cursor dari meta halaman sebelumnya"
// @Success 200 {object} model.WebResponse{data=[]model.User}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Failure 422 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /admin/users [get]
func (s *UserService) List(c *fiber.Ctx) error {
	var q model.UserListQuery
	if err := c.QueryParser(&q); err != nil {
		return helper.BadRequest("query parameter tidak valid")
	}
	if fields := helper.ValidateStruct(q); fields != nil {
		return helper.Validation(fields)
	}

	cursor, err := helper.DecodeCursor(q.Cursor)
	if err != nil {
		return err
	}
	limit := helper.NormalizeLimit(q.Limit)

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	rows, err := s.users.List(ctx, s.pool, model.UserListFilter{
		Role:   q.Role,
		Search: strings.TrimSpace(q.Search),
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		return helper.Internal(err)
	}

	page, meta := helper.Paginate(rows, limit, func(u model.User) model.Cursor {
		return model.Cursor{CreatedAt: u.CreatedAt, ID: u.ID}
	})
	return helper.SuccessCursor(c, "daftar pengguna", page, &meta)
}

// GetUser godoc
// @Summary Detail pengguna (Admin)
// @Description Detail satu pengguna berdasarkan id.
// @Tags users
// @Produce json
// @Param id path int true "ID pengguna"
// @Success 200 {object} model.WebResponse{data=model.User}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Failure 404 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /admin/users/{id} [get]
func (s *UserService) Get(c *fiber.Ctx) error {
	id, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id pengguna tidak valid")
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	user, err := s.users.FindByID(ctx, s.pool, id)
	if err != nil {
		return userError(err)
	}
	return helper.Success(c, fiber.StatusOK, "OK", "detail pengguna", user)
}

// UpdateUserRole godoc
// @Summary Ubah role pengguna (Admin)
// @Description Mengubah role pengguna dan mencabut semua refresh token miliknya supaya sesi lama tidak memakai permission lama.
// @Tags users
// @Accept json
// @Produce json
// @Param id path int true "ID pengguna"
// @Param body body model.UpdateRoleRequest true "Role tujuan"
// @Success 200 {object} model.WebResponse{data=model.User}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Failure 404 {object} model.ErrorResponse
// @Failure 422 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /admin/users/{id}/role [patch]
// UpdateRole mengubah role pengguna. Semua refresh token pengguna dicabut supaya
// sesi lama tidak terus memakai permission role sebelumnya.
func (s *UserService) UpdateRole(c *fiber.Ctx) error {
	id, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id pengguna tidak valid")
	}

	var req model.UpdateRoleRequest
	if err := c.BodyParser(&req); err != nil {
		return helper.BadRequest("body JSON tidak valid")
	}
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	if fields := ValidateUpdateRole(req); len(fields) > 0 {
		return helper.Validation(fields)
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	var updated *model.User
	err := s.tx.WithTx(ctx, func(tx repository.DBTX) error {
		var err error
		updated, err = s.users.UpdateRole(ctx, tx, id, req.Role)
		if err != nil {
			return err
		}
		return s.tokens.RevokeAllForUser(ctx, tx, id)
	})
	if err != nil {
		return userError(err)
	}
	return helper.Success(c, fiber.StatusOK, "OK", "role pengguna menjadi "+updated.Role, updated)
}

// UpdateUserName godoc
// @Summary Ubah nama pengguna (Admin)
// @Description Mengubah nama tampilan pengguna.
// @Tags users
// @Accept json
// @Produce json
// @Param id path int true "ID pengguna"
// @Param body body model.UpdateNameRequest true "Nama baru"
// @Success 200 {object} model.WebResponse{data=model.User}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Failure 404 {object} model.ErrorResponse
// @Failure 422 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /admin/users/{id}/name [patch]
// UpdateName mengubah nama tampilan pengguna.
func (s *UserService) UpdateName(c *fiber.Ctx) error {
	id, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id pengguna tidak valid")
	}

	var req model.UpdateNameRequest
	if err := c.BodyParser(&req); err != nil {
		return helper.BadRequest("body JSON tidak valid")
	}
	req.Name = strings.TrimSpace(req.Name)
	if fields := ValidateUpdateName(req); len(fields) > 0 {
		return helper.Validation(fields)
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	updated, err := s.users.UpdateName(ctx, s.pool, id, req.Name)
	if err != nil {
		return userError(err)
	}
	return helper.Success(c, fiber.StatusOK, "OK", "nama pengguna berhasil diubah", updated)
}

// SetUserActive godoc
// @Summary Aktifkan atau nonaktifkan akun (Admin)
// @Description Mengubah status aktif akun. Saat dinonaktifkan, semua refresh token pengguna dicabut.
// @Tags users
// @Accept json
// @Produce json
// @Param id path int true "ID pengguna"
// @Param body body model.SetActiveRequest true "Status aktif"
// @Success 200 {object} model.WebResponse{data=model.User}
// @Failure 401 {object} model.ErrorResponse
// @Failure 403 {object} model.ErrorResponse
// @Failure 404 {object} model.ErrorResponse
// @Failure 422 {object} model.ErrorResponse
// @Security BearerAuth
// @Router /admin/users/{id}/active [patch]
// SetActive mengaktifkan atau menonaktifkan akun. Saat dinonaktifkan, semua
// refresh token pengguna dicabut supaya sesi lama tidak terus berjalan.
func (s *UserService) SetActive(c *fiber.Ctx) error {
	id, ok := helper.ParamID(c)
	if !ok {
		return helper.BadRequest("id pengguna tidak valid")
	}

	var req model.SetActiveRequest
	if err := c.BodyParser(&req); err != nil {
		return helper.BadRequest("body JSON tidak valid")
	}
	if fields := ValidateSetActive(req); len(fields) > 0 {
		return helper.Validation(fields)
	}

	ctx, cancel := helper.RequestContext(c)
	defer cancel()

	var updated *model.User
	err := s.tx.WithTx(ctx, func(tx repository.DBTX) error {
		var err error
		updated, err = s.users.SetActive(ctx, tx, id, *req.IsActive)
		if err != nil {
			return err
		}
		if !*req.IsActive {
			return s.tokens.RevokeAllForUser(ctx, tx, id)
		}
		return nil
	})
	if err != nil {
		return userError(err)
	}

	message := "akun pengguna berhasil diaktifkan"
	if !updated.IsActive {
		message = "akun pengguna berhasil dinonaktifkan"
	}
	return helper.Success(c, fiber.StatusOK, "OK", message, updated)
}
