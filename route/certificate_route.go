package route

import (
	"github.com/gofiber/fiber/v2"

	"bansos-backend/app/service"
	"bansos-backend/middleware"
)

func RegisterCertificateRoutes(api fiber.Router, svc *service.CertificateService, perms middleware.PermissionSet) {
	api.Get("/certificates/verify/:serial", svc.Verify)

	certs := api.Group("/certificates", middleware.RequireAuth)
	certs.Get("/mine", middleware.RequirePermission(perms, "certificate:read:own"), svc.Mine)
	certs.Post("/", middleware.RequirePermission(perms, "certificate:issue"), middleware.RequireJSON, svc.Issue)
	certs.Patch("/:id/revoke", middleware.RequirePermission(perms, "certificate:issue"), svc.Revoke)
}