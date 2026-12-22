package main

import (
	"fmt"
	"log"
	"os"
	"vendel/commands"
	"vendel/cronjobs"
	"vendel/handlers"
	"vendel/hooks"
	"vendel/middleware"
	"vendel/services"
	"vendel/services/smsprovider"
	"vendel/ui"

	_ "vendel/migrations"

	"ganigeorgiev.com/pocketbase/pocketbase"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/plugins/migratecmd"
	"github.com/joho/godotenv"
)

// version is set at build time via -ldflags "-X main.version=..."
var version = "dev"

func main() {
	// Load .env file (from cwd or parent dir)
	_ = godotenv.Load()
	_ = godotenv.Load("../.env")

	app := pocketbase.New()

	// Enable auto-migration in dev mode
	isGoRun := os.Getenv("ENVIRONMENT") != "production"
	migratecmd.MustRegister(app, app.RootCmd, migratecmd.Config{
		Automigrate: isGoRun,
	})

	// ── Bootstrap services on serve ──────────────────────────────────
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		services.InitFCM(se.App)
		seedSuperuser(se.App)
		configureOAuth(se.App)
		configureSMTP(se.App)
		configureEmailTemplates(se.App)
		configureAuthSecurity(se.App)
		configureRateLimits(se.App)
		configureCORS(se)

		// A browser whose session expired still sends its old token: treat it as a visitor, so it can sign in again,
		// instead of PocketBase's 401 on every request. Routes that need a user still answer 401.
		se.Router.Unbind(apis.DefaultRejectUnknownTokenMiddlewareId)

		if os.Getenv("WEBHOOK_ENCRYPTION_KEY") == "" {
			return fmt.Errorf("WEBHOOK_ENCRYPTION_KEY environment variable is required")
		}

		// Bootstrap the AWS End User Messaging device when enabled. Logged
		// (not fatal) so a transient provider misconfig does not block startup.
		if err := smsprovider.EnsureAEUMDevice(se.App); err != nil {
			se.App.Logger().Error("failed to bootstrap AEUM device", "err", err)
		}

		// Custom API routes
		handlers.RegisterSMSRoutes(se)
		handlers.RegisterAEUMEventRoutes(se)
		handlers.RegisterPlanRoutes(se)
		handlers.RegisterUserWebhookRoutes(se)
		handlers.RegisterWebhookRoutes(se)
		handlers.RegisterApiKeyRoutes(se)
		handlers.RegisterContactRoutes(se)
		handlers.RegisterUtilRoutes(se)
		handlers.RegisterPromoRoutes(se)
		handlers.RegisterDeviceListRoutes(se)

		// Global middleware
		se.Router.BindFunc(middleware.SecurityHeadersMiddleware)
		se.Router.BindFunc(middleware.MaintenanceMiddleware(se.App))

		// Serve embedded frontend (SPA catch-all, must be last)
		se.Router.GET("/{path...}", apis.Static(ui.DistDirFS, true))

		return se.Next()
	})

	// ── Hooks ────────────────────────────────────────────────────────
	hooks.RegisterAuthHooks(app)
	hooks.RegisterUserHooks(app)
	hooks.RegisterDeviceHooks(app)
	hooks.RegisterWebhookHooks(app)
	hooks.RegisterApiKeyHooks(app)
	hooks.RegisterScheduledSMSHooks(app)
	hooks.RegisterEncryptionHooks(app)
	hooks.RegisterRealtimeHooks(app)

	// ── Cron jobs ────────────────────────────────────────────────────
	cronjobs.RegisterCronJobs(app)

	// ── CLI commands ─────────────────────────────────────────────────
	app.RootCmd.AddCommand(commands.NewUpdateCommand(version))

	// ── Start ────────────────────────────────────────────────────────
	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
}
