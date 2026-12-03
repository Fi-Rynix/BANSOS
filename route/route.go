package route

import (
	"context"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/swagger"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"bansos-backend/app/repository"
	"bansos-backend/app/service"
	"bansos-backend/helper"
	"bansos-backend/middleware"
)

type Dependencies struct {
	Pool          *pgxpool.Pool
	Mongo         *mongo.Client
	MongoDatabase string
	EnableSwagger bool

	AuthService *service.AuthService
	UserService *service.UserService
	Permissions middleware.PermissionSet
}

func Register(app *fiber.App, deps Dependencies) {
	if deps.EnableSwagger {
		// Swagger UI: http://localhost:3000/swagger/index.html
		app.Get("/swagger/*", swagger.HandlerDefault)
	}

	api := app.Group("/api/v1")
	api.Get("/health", healthCheck(deps.Pool, deps.Mongo))

	perms := deps.Permissions
	api.Get("/me", middleware.RequireAuth, currentUser)
	api.Get("/admin/users/:id", middleware.RequireAuth,
		middleware.RequirePermission(perms, "user:manage"),
		middleware.RequireSelf("id"), currentUser)

	auth := api.Group("/auth", middleware.RequireJSON)
	auth.Post("/register", deps.AuthService.Register)
	auth.Post("/login", middleware.LoginRateLimiter(), deps.AuthService.Login)
	auth.Post("/refresh", deps.AuthService.Refresh)
	auth.Post("/logout", deps.AuthService.Logout)
	auth.Get("/me", middleware.RequireAuth, deps.AuthService.Me)

	users := api.Group("/admin/users", middleware.RequireAuth, middleware.RequirePermission(perms, "user:manage"))
	users.Get("/", deps.UserService.List)
	users.Get("/:id", deps.UserService.Get)
	users.Patch("/:id/role", middleware.RequireJSON, deps.UserService.UpdateRole)
	users.Patch("/:id/name", middleware.RequireJSON, deps.UserService.UpdateName)
	users.Patch("/:id/active", middleware.RequireJSON, deps.UserService.SetActive)

	moduleRepo := repository.NewModuleRepository()
	moduleService := service.NewModuleService(deps.Pool, moduleRepo, perms)
	RegisterModuleRoutes(api, moduleService, perms)

	batchRepo := repository.NewBatchRepository()
	batchService := service.NewBatchService(deps.Pool, batchRepo, moduleRepo, perms)
	RegisterBatchRoutes(api, batchService, perms)

	outboxRepo := repository.NewOutboxRepository(deps.Pool)
	claimService := service.NewClaimService(deps.Pool, repository.NewClaimRepository(), batchRepo, moduleRepo, outboxRepo, perms)
	RegisterClaimRoutes(api, claimService, perms)

	contentRepo := repository.NewContentRepository(deps.Mongo.Database(deps.MongoDatabase))
	if err := contentRepo.EnsureIndexes(context.Background()); err != nil {
		panic(fmt.Sprintf("gagal membuat index MongoDB: %v", err))
	}
	contentService := service.NewContentService(deps.Pool, contentRepo, moduleRepo, perms)
	RegisterContentRoutes(api, contentService, perms)

	progressRepo := repository.NewProgressRepository(deps.Mongo.Database(deps.MongoDatabase))
	if err := progressRepo.EnsureIndexes(context.Background()); err != nil {
		panic(fmt.Sprintf("gagal membuat index progres MongoDB: %v", err))
	}
	progressService := service.NewProgressService(deps.Pool, repository.NewClaimRepository(), progressRepo, contentRepo, moduleRepo)
	RegisterProgressRoutes(api, progressService, perms)

	certService := service.NewCertificateService(
		deps.Pool,
		repository.NewCertificateRepository(),
		repository.NewClaimRepository(),
		repository.NewBatchRepository(),
		moduleRepo,
		repository.NewUserRepository(),
		progressRepo,
		contentRepo,
		outboxRepo,
	)
	RegisterCertificateRoutes(api, certService, perms)
}

func currentUser(c *fiber.Ctx) error {
	user, ok := helper.CurrentUser(c)
	if !ok {
		return helper.Unauthorized("belum terautentikasi")
	}
	return helper.Success(c, fiber.StatusOK, "OK", "identitas token", user)
}

func healthCheck(pool *pgxpool.Pool, mongoClient *mongo.Client) fiber.Handler {
	return func(c *fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.UserContext(), 2*time.Second)
		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			return helper.ServiceUnavailable("PostgreSQL tidak dapat dihubungi")
		}
		if err := mongoClient.Ping(ctx, nil); err != nil {
			return helper.ServiceUnavailable("MongoDB tidak dapat dihubungi")
		}
		return helper.Success(c, fiber.StatusOK, "OK",
			"server, PostgreSQL, dan MongoDB berjalan", nil)
	}
}