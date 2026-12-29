package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/MohdFarhanS/sentinelix-backend/config"
	deliveryhttp "github.com/MohdFarhanS/sentinelix-backend/internal/delivery/http"
	"github.com/MohdFarhanS/sentinelix-backend/internal/delivery/ws"
	"github.com/MohdFarhanS/sentinelix-backend/internal/notifier"
	"github.com/MohdFarhanS/sentinelix-backend/internal/repository/postgres"
	redisrepo "github.com/MohdFarhanS/sentinelix-backend/internal/repository/redis"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/jwt"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	ctx := context.Background()
	dbPool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer dbPool.Close()

	if err := dbPool.Ping(ctx); err != nil {
		log.Fatalf("failed to ping database: %v", err)
	}

	redisOpt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		log.Fatalf("invalid REDIS_URL: %v", err)
	}
	redisClient := redis.NewClient(redisOpt)
	defer func() { _ = redisClient.Close() }()

	if err := redisClient.Ping(ctx).Err(); err != nil {
		log.Fatalf("failed to ping redis: %v", err)
	}

	logger := zerolog.New(os.Stdout).With().Timestamp().Logger()

	// Offline Ed25519 license verification (Sprint 11) — never crashes on
	// missing, expired, or soft-locked keys so ingestion and data access
	// remain uninterrupted. Never log raw cfg.LicenseKey.
	licenseVerifier, err := license.NewVerifier()
	if err != nil {
		log.Fatalf("failed to initialize license verifier: %v", err)
	}
	licenseState, licenseErr := licenseVerifier.Verify(cfg.LicenseKey)
	if licenseErr != nil {
		logger.Warn().
			Err(licenseErr).
			Str("license_status", string(licenseState.Status)).
			Msg("license verification did not activate a commercial tier")
	} else if !licenseState.Valid {
		logger.Warn().
			Str("license_status", string(licenseState.Status)).
			Str("license_tier", string(licenseState.Tier)).
			Str("license_id", licenseState.LicenseID).
			Str("customer", licenseState.Customer).
			Msg(licenseState.Message)
	} else {
		logger.Info().
			Str("license_status", string(licenseState.Status)).
			Str("license_tier", string(licenseState.Tier)).
			Str("license_id", licenseState.LicenseID).
			Str("customer", licenseState.Customer).
			Msg("offline license verified")
	}

	// Rate limiters (Sprint 2 + Sprint 9 + Sprint 11)
	ingestRateLimiter := redisrepo.NewRateLimiter(redisClient, "ratelimit:ingest", 100, time.Minute)
	loginIPLimiter := redisrepo.NewRateLimiter(redisClient, "ratelimit:login:ip", 10, 15*time.Minute)
	loginEmailLimiter := redisrepo.NewRateLimiter(redisClient, "ratelimit:login:email", 5, 15*time.Minute)
	forgotIPLimiter := redisrepo.NewRateLimiter(redisClient, "ratelimit:forgot_password:ip", 5, 15*time.Minute)
	forgotEmailLimiter := redisrepo.NewRateLimiter(redisClient, "ratelimit:forgot_password:email", 3, 15*time.Minute)
	resetIPLimiter := redisrepo.NewRateLimiter(redisClient, "ratelimit:reset_password:ip", 10, 15*time.Minute)
	inviteAcceptIPLimiter := redisrepo.NewRateLimiter(redisClient, "ratelimit:invite:accept:ip", 10, 15*time.Minute)
	dashboardRateLimiter := redisrepo.NewRateLimiter(redisClient, "ratelimit:dashboard", 300, time.Minute)

	// Wiring audit log, organizations, users, and email driver (Sprint 9 + Sprint 11)
	auditLogRepo := postgres.NewAuditLogRepository(dbPool)
	orgRepo := postgres.NewOrganizationRepository(dbPool)
	userRepo := postgres.NewUserRepository(dbPool)
	refreshTokenRepo := postgres.NewRefreshTokenRepository(dbPool)
	passwordResetRepo := postgres.NewPasswordResetTokenRepository(dbPool)
	jwtManager := jwt.NewManager(cfg.JWTSecret, 15*time.Minute)

	emailSender := notifier.NewEmailSender(notifier.EmailConfig{
		SMTPHost:     cfg.SMTPHost,
		SMTPPort:     cfg.SMTPPort,
		SMTPUser:     cfg.SMTPUser,
		SMTPPass:     cfg.SMTPPass,
		ResendAPIKey: cfg.ResendAPIKey,
		FromAddress:  cfg.EmailFromAddress,
	}, logger)

	// License seat counter counts distinct active organization members.
	licenseUsecase := usecase.NewLicenseUsecase(licenseVerifier, cfg.LicenseKey, orgRepo)
	licenseHandler := deliveryhttp.NewLicenseHandler(licenseUsecase)

	orgUsecase := usecase.NewOrganizationUsecase(orgRepo, userRepo, auditLogRepo, licenseUsecase, inviteAcceptIPLimiter, cfg.FrontendURL, logger)
	orgHandler := deliveryhttp.NewOrganizationHandler(orgUsecase, logger)

	// Wiring auth (Sprint 1 + Sprint 9 + Sprint 11 bootstrap, auto-lock, forgot/reset password)
	authUsecase := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:           userRepo,
		RefreshTokenRepo:   refreshTokenRepo,
		PasswordResetRepo:  passwordResetRepo,
		OrgCreator:         orgRepo,
		InviteAcceptor:     orgUsecase,
		AuditLogRepo:       auditLogRepo,
		EmailSender:        emailSender,
		JWTManager:         jwtManager,
		IPLimiter:          loginIPLimiter,
		EmailLimiter:       loginEmailLimiter,
		ForgotIPLimiter:    forgotIPLimiter,
		ForgotEmailLimiter: forgotEmailLimiter,
		ResetIPLimiter:     resetIPLimiter,
		AllowPublicSignup:  cfg.AllowPublicSignup,
		FrontendURL:        cfg.FrontendURL,
		Logger:             logger,
	})
	if bootstrapped, bootErr := authUsecase.BootstrapInitialAdmin(ctx, cfg.InitialAdminEmail, cfg.InitialAdminPassword); bootErr != nil {
		logger.Warn().Err(bootErr).Msg("initial admin bootstrap skipped due to configuration error")
	} else if bootstrapped {
		logger.Info().Str("email", cfg.InitialAdminEmail).Msg("initial owner account bootstrapped from environment")
	}
	authHandler := deliveryhttp.NewAuthHandler(authUsecase, cfg.Env == "production")

	// Wiring ingest (Sprint 2) — projectRepo di-reuse di bawah buat project & issue usecase
	projectRepo := postgres.NewProjectRepository(dbPool)
	eventQueue := redisrepo.NewEventQueue(redisClient)
	// cachedProjectRepo — dipakai ingestUsecase untuk hot path GetByAPIKeyHash,
	// dan disuntikkan ke projectUsecase khusus sebagai APIKeyCacheInvalidator
	// agar rotasi/hapus key langsung menginvalidasi cache Redis.
	cachedProjectRepo := redisrepo.NewCachedProjectRepository(projectRepo, redisClient)
	ingestUsecase := usecase.NewIngestEventUsecase(cachedProjectRepo, ingestRateLimiter, eventQueue, logger)
	ingestHandler := deliveryhttp.NewIngestHandler(ingestUsecase)

	// Wiring WebSocket hub (Sprint 5) — broadcaster di-reuse buat issue status
	// update (Sprint 11) dan MonitorSyncPublisher (Sprint 7).
	hub := ws.NewHub(logger)
	broadcaster := redisrepo.NewBroadcaster(redisClient)
	go ws.RunSubscriber(ctx, hub, broadcaster)

	// Wiring project & issue (prasyarat Sprint 4, org RBAC + rotate-key + issue triage Sprint 11)
	issueRepo := postgres.NewIssueRepository(dbPool)
	eventRepo := postgres.NewEventRepository(dbPool)
	projectUsecase := usecase.NewProjectUsecase(projectRepo, orgRepo, auditLogRepo, cachedProjectRepo, logger)
	issueUsecase := usecase.NewIssueUsecase(issueRepo, projectRepo, eventRepo, orgRepo, auditLogRepo, broadcaster, logger)
	wsHandler := deliveryhttp.NewWSHandler(hub, projectUsecase, logger)
	projectHandler := deliveryhttp.NewProjectHandler(projectUsecase)
	issueHandler := deliveryhttp.NewIssueHandler(issueUsecase)

	// Wiring alert rule (Sprint 6, org RBAC Sprint 11)
	alertRuleRepo := postgres.NewAlertRuleRepository(dbPool)
	alertRuleUsecase := usecase.NewAlertRuleUsecase(alertRuleRepo, projectRepo, orgRepo, auditLogRepo, logger)
	alertRuleHandler := deliveryhttp.NewAlertRuleHandler(alertRuleUsecase)

	// Wiring monitor (Sprint 7, org RBAC Sprint 11)
	monitorRepo := postgres.NewMonitorRepository(dbPool)
	monitorCheckRepo := postgres.NewMonitorCheckRepository(dbPool)
	monitorUsecase := usecase.NewMonitorUsecase(monitorRepo, monitorCheckRepo, projectRepo, orgRepo, broadcaster)
	monitorHandler := deliveryhttp.NewMonitorHandler(monitorUsecase, logger)

	router := deliveryhttp.NewRouter(
		authHandler,
		ingestHandler,
		projectHandler,
		issueHandler,
		alertRuleHandler,
		monitorHandler,
		orgHandler,
		licenseHandler,
		wsHandler,
		orgRepo,
		jwtManager,
		dashboardRateLimiter,
		cfg.FrontendURL,
	)

	log.Printf("server running on port %s (env: %s)", cfg.Port, cfg.Env)
	if err := http.ListenAndServe(":"+cfg.Port, router); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
