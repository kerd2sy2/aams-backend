package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"regexp"
	"strings"
	"syscall"
	"time"

	"delivery-backend/internal/modules/attendance"
	"delivery-backend/internal/modules/auth"
	"delivery-backend/internal/modules/custody"
	"delivery-backend/internal/modules/employee"
	"delivery-backend/internal/modules/fleet"
	"delivery-backend/internal/modules/grocery"
	"delivery-backend/internal/modules/hr_legal"
	"delivery-backend/internal/modules/inventory"
	"delivery-backend/internal/modules/maintenance"
	"delivery-backend/internal/modules/mcp"
	"delivery-backend/internal/modules/operation_video"
	"delivery-backend/internal/modules/rewards"
	"delivery-backend/internal/modules/system"
	"delivery-backend/internal/modules/target"
	"delivery-backend/internal/modules/ticket"
	"delivery-backend/internal/modules/work"
	"delivery-backend/internal/repository"
	"delivery-backend/internal/service"
	"delivery-backend/pkg/backup"
	"delivery-backend/pkg/cache"
	"delivery-backend/pkg/config"
	"delivery-backend/pkg/database"
	"delivery-backend/pkg/middleware"

	"github.com/getsentry/sentry-go"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// isolatedModuleGroup wraps a module's route group in a Bulkhead panic-recovery shield
// and a strict context timeout so no single module failure can ever affect sibling modules.
func isolatedModuleGroup(parent *gin.RouterGroup, moduleName string, timeout time.Duration) *gin.RouterGroup {
	g := parent.Group("")
	g.Use(
		middleware.ModuleIsolationMiddleware(moduleName),
		middleware.ModuleTimeoutMiddleware(timeout),
	)
	return g
}

func main() {
	riyadhLoc, err := time.LoadLocation("Asia/Riyadh")
	if err != nil {
		log.Fatalf("Failed to load Asia/Riyadh timezone: %v", err)
	}
	time.Local = riyadhLoc
	log.Println("Timezone set to Asia/Riyadh (UTC+3)")

	cfg := config.LoadConfig()

	if dsn := strings.TrimSpace(os.Getenv("SENTRY_DSN")); dsn != "" {
		env := strings.TrimSpace(os.Getenv("SENTRY_ENVIRONMENT"))
		if env == "" {
			env = strings.TrimSpace(os.Getenv("APP_ENV"))
		}
		if env == "" {
			env = strings.TrimSpace(os.Getenv("GIN_MODE"))
		}
		if env == "" {
			env = "production"
		}
		if err := sentry.Init(sentry.ClientOptions{
			Dsn:              dsn,
			Environment:      env,
			TracesSampleRate: 0.15,
		}); err != nil {
			log.Printf("[SENTRY] Failed to initialize Sentry SDK: %v", err)
		} else {
			defer sentry.Flush(2 * time.Second)
			log.Printf("[SENTRY] Initialized (environment=%s)", env)
		}
	}

	db, err := database.InitDB(cfg)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}

	// Initialize optional Redis client (gracefully disabled if unreachable)
	cache.InitRedis("")

	backupDir := os.Getenv("BACKUP_DIR")
	if backupDir == "" {
		backupDir = "./backups"
	}
	backupSvc := backup.NewService(cfg.PGDumpPath, cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName, backupDir, 600*time.Second, 50)
	go backupSvc.Start()

	seedDemoReviewer(db)
	startIqamaExpirationChecker(db)
	startNotificationArchiver(db)

	adminRepo := repository.NewAdminRepository(db)
	empRepo := repository.NewEmployeeRepository(db)

	storageService := service.NewStorageService(cfg)
	driveMediaSvc := service.NewDriveMediaService(db, "./uploads")
	service.SetGlobalDriveMedia(driveMediaSvc)
	driveMediaSvc.Start()
	auditRepo := repository.NewAuditRepository(db)
	auditService := service.NewAuditService(auditRepo)

	service.InitFCM("")

	// Initialize Bounded Context Modules (Modular Monolith Architecture)
	authModule := auth.NewModule(db, cfg)
	systemModule := system.NewModule(db)
	ticketModule := ticket.NewModule(db, nil, nil)
	inventoryModule := inventory.NewModule(db)
	fleetModule := fleet.NewModule(db, storageService, auditService, inventoryModule.Contract)
	maintenanceModule := maintenance.NewModule(db)
	custodyModule := custody.NewModule(db, storageService)
	groceryModule := grocery.NewModule(db, storageService)
	hrLegalModule := hr_legal.NewModule(db)
	attendanceModule := attendance.NewModule(db)
	workModule := work.NewModule(db, storageService, auditService)
	targetModule := target.NewModule(db)
	employeeModule := employee.NewModule(db, storageService)
	operationVideoModule := operation_video.NewModule(db, "./uploads")
	rewardsModule := rewards.NewModule(db)
	mcpModule := mcp.NewModule(db, cfg, adminRepo, auditService, workModule.Service)

	startOperationVideoCleanupWorker(operationVideoModule.Service, "./uploads")

	if os.Getenv("GIN_MODE") != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	configureTrustedProxies(r)

	r.Use(middleware.SecurityHeaders())
	r.Use(func(c *gin.Context) {
		reqID := strings.TrimSpace(c.GetHeader("X-Request-ID"))
		if reqID == "" || len(reqID) > 64 {
			reqID = uuid.NewString()[:8]
		}
		c.Set("request_id", reqID)
		c.Header("X-Request-ID", reqID)
		c.Next()
	})
	tokenQueryRegex := regexp.MustCompile(`(?i)(token=)[^&]+`)
	r.Use(gin.LoggerWithFormatter(func(param gin.LogFormatterParams) string {
		reqPath := param.Path
		if strings.Contains(strings.ToLower(reqPath), "token=") {
			reqPath = tokenQueryRegex.ReplaceAllString(reqPath, "${1}[REDACTED]")
		}
		reqID, _ := param.Keys["request_id"].(string)
		actor := "-"
		if aid, ok := param.Keys["admin_id"]; ok && aid != nil {
			actor = fmt.Sprintf("adm:%v", aid)
		} else if eid, ok := param.Keys["employee_id"]; ok && eid != nil {
			actor = fmt.Sprintf("emp:%v", eid)
		}
		return fmt.Sprintf("[GIN] %v | %3d | %13v | %15s | req=%s | actor=%s | %-7s %#v\n%s",
			param.TimeStamp.Format("2006/01/02 - 15:04:05"),
			param.StatusCode, param.Latency, param.ClientIP, reqID, actor, param.Method, reqPath, param.ErrorMessage,
		)
	}))
	r.Use(gin.Recovery())
	r.Use(cors.New(buildCORSConfig(cfg.AllowedOrigins)))
	r.Use(middleware.RateLimiter(1200, time.Minute))

	configureStaticUploads(r, driveMediaSvc)

	serverStartTime := time.Now()
	system.RegisterPrivacyRoutes(r)
	system.RegisterCoreHealthRoutes(r, db, serverStartTime)
	system.RegisterAppVersionRoute(r)

	// 1. Unauthenticated Public Routes (Bulkhead Protected)
	authModule.RegisterPublicRoutes(r)
	systemModule.RegisterPublicRoutes(r)
	hrLegalModule.RegisterPublicRoutes(r)
	mcpModule.RegisterRoutes(r)

	// 2. Protected Authenticated Routes (JWT + Per-Module Bulkhead & Context Timeout)
	protected := r.Group("/api/v1")
	protected.Use(middleware.AuthMiddleware(cfg.JWTSecret, adminRepo, empRepo))
	{
		system.RegisterProtectedSystemPerformanceRoute(protected, db, serverStartTime)
		authModule.RegisterRoutes(isolatedModuleGroup(protected, "auth", 15*time.Second))
		employeeModule.RegisterRoutes(isolatedModuleGroup(protected, "employee", 25*time.Second))
		workModule.RegisterRoutes(isolatedModuleGroup(protected, "work", 45*time.Second))
		fleetModule.RegisterRoutes(isolatedModuleGroup(protected, "fleet", 25*time.Second))
		inventoryModule.RegisterRoutes(isolatedModuleGroup(protected, "inventory", 20*time.Second))
		maintenanceModule.RegisterRoutes(isolatedModuleGroup(protected, "maintenance", 20*time.Second))
		attendanceModule.RegisterRoutes(isolatedModuleGroup(protected, "attendance", 20*time.Second))
		custodyModule.RegisterRoutes(isolatedModuleGroup(protected, "custody", 30*time.Second))
		groceryModule.RegisterRoutes(isolatedModuleGroup(protected, "grocery", 30*time.Second))
		hrLegalModule.RegisterRoutes(isolatedModuleGroup(protected, "hr_legal", 25*time.Second))
		ticketModule.RegisterRoutes(isolatedModuleGroup(protected, "ticket", 45*time.Second))
		targetModule.RegisterRoutes(isolatedModuleGroup(protected, "target", 30*time.Second))
		systemModule.RegisterRoutes(isolatedModuleGroup(protected, "system", 15*time.Second))
		operationVideoModule.RegisterRoutes(isolatedModuleGroup(protected, "operation_video", 45*time.Second))
		rewardsModule.RegisterRoutes(isolatedModuleGroup(protected, "rewards", 20*time.Second))
	}

	stopTestAccountCleanup := system.StartTestAccountCleanupWorker(db)

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		log.Printf("Server starting on port %s...", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("Shutting down server...")

	backupSvc.Stop()
	driveMediaSvc.Stop()
	stopTestAccountCleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
	_ = cache.CloseRedis()
	log.Println("Server exited gracefully")
}

// configureStaticUploads serves public uploaded assets while blocking direct static
// access to protected operation videos (which must flow through RBAC stream routes).
func configureStaticUploads(r *gin.Engine, driveMedia ...*service.DriveMediaService) {
	r.Use(func(c *gin.Context) {
		cleanPath := strings.ToLower(path.Clean(c.Request.URL.Path))
		if strings.HasPrefix(cleanPath, "/uploads/operation_videos") ||
			strings.HasPrefix(cleanPath, "/api/v1/uploads/operation_videos") ||
			strings.Contains(cleanPath, "/operation_videos/") {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "غير مصرح بالوصول المباشر للفيديوهات"})
			return
		}
		c.Next()
	})
	if len(driveMedia) > 0 && driveMedia[0] != nil {
		dm := driveMedia[0]
		r.GET("/uploads/*filepath", dm.ServeUpload)
		r.HEAD("/uploads/*filepath", dm.ServeUpload)
		r.GET("/api/v1/uploads/*filepath", dm.ServeUpload)
		r.HEAD("/api/v1/uploads/*filepath", dm.ServeUpload)
		return
	}
	r.Static("/uploads", "./uploads")
	r.Static("/api/v1/uploads", "./uploads")
}

func buildCORSConfig(rawAllowedOrigins string) cors.Config {
	corsConfig := cors.DefaultConfig()
	rawOrigins := strings.Split(rawAllowedOrigins, ",")
	allowedOrigins := make([]string, 0, len(rawOrigins))
	hasWildcard := false
	for _, origin := range rawOrigins {
		trimmed := strings.TrimSpace(origin)
		if trimmed != "" {
			allowedOrigins = append(allowedOrigins, trimmed)
			if trimmed == "*" {
				hasWildcard = true
			}
		}
	}
	if hasWildcard {
		corsConfig.AllowAllOrigins = true
		corsConfig.AllowCredentials = false
	} else {
		corsConfig.AllowOrigins = allowedOrigins
		corsConfig.AllowCredentials = true
		corsConfig.AllowOriginFunc = func(origin string) bool {
			for _, o := range allowedOrigins {
				if strings.TrimSpace(o) == origin {
					return true
				}
			}
			return origin == "https://kerd2sy.com" || (strings.HasPrefix(origin, "https://") && strings.HasSuffix(origin, ".kerd2sy.com"))
		}
	}
	corsConfig.AllowHeaders = []string{"Origin", "Content-Length", "Content-Type", "Authorization", "Accept", "X-Requested-With", "X-Branch-ID", "X-App-ID", "X-App-Name", "Cache-Control", "Pragma", "Mcp-Session-Id", "MCP-Protocol-Version"}
	corsConfig.AllowMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}
	return corsConfig
}

func configureTrustedProxies(r *gin.Engine) {
	r.TrustedPlatform = gin.PlatformCloudflare
	raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	var proxies []string
	if raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				proxies = append(proxies, p)
			}
		}
	} else {
		// Default to loopback reverse proxies + Cloudflare edge CIDRs so arbitrary callers cannot spoof CF-Connecting-IP.
		proxies = []string{
			"127.0.0.1/32",
			"::1/128",
			"173.245.48.0/20",
			"103.21.244.0/22",
			"103.22.200.0/22",
			"103.31.4.0/22",
			"141.101.64.0/18",
			"108.162.192.0/18",
			"190.93.240.0/20",
			"188.114.96.0/20",
			"197.234.240.0/22",
			"198.41.128.0/17",
			"162.158.0.0/15",
			"104.16.0.0/13",
			"104.24.0.0/14",
			"172.64.0.0/13",
			"131.0.72.0/22",
			"2400:cb00::/32",
			"2606:4700::/32",
			"2803:f800::/32",
			"2405:b500::/32",
			"2405:8100::/32",
			"2a06:98c0::/29",
			"2c0f:f248::/32",
		}
	}
	if err := r.SetTrustedProxies(proxies); err != nil {
		log.Printf("[SECURITY] Failed to configure trusted proxies: %v", err)
	}
}
