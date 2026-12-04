package route

import (
	"github.com/gofiber/fiber/v2"

	"bansos-backend/app/service"
	"bansos-backend/middleware"
)

func RegisterProgressRoutes(api fiber.Router, svc *service.ProgressService, perms middleware.PermissionSet) {
	progress := api.Group("/me/progress", middleware.RequireAuth)

	progress.Get("/", middleware.RequirePermission(perms, "progress:read:own"), svc.List)
	progress.Get("/:id", middleware.RequirePermission(perms, "progress:read:own"), svc.Get)
	progress.Post("/:id/lessons", middleware.RequirePermission(perms, "progress:write:own"), middleware.RequireJSON, svc.CompleteLesson)
	progress.Post("/:id/quizzes", middleware.RequirePermission(perms, "progress:write:own"), middleware.RequireJSON, svc.SubmitQuiz)
}
