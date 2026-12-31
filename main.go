package main

import (
	rediscache "coffeeproyect/internal/cache/redis"
	"coffeeproyect/internal/db"
	"coffeeproyect/internal/email"
	"coffeeproyect/internal/event"
	"coffeeproyect/internal/handler"
	"coffeeproyect/internal/middleware"
	"coffeeproyect/internal/notification"
	"coffeeproyect/internal/notification/smtp"
	"coffeeproyect/internal/service"
	"coffeeproyect/internal/store"
	memorystore "coffeeproyect/internal/store/memory"
	pgstore "coffeeproyect/internal/store/postgres"
	redistore "coffeeproyect/internal/store/redis"
	"coffeeproyect/routes"
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

const (
	defaultPort         = "8080"
	readHeaderTimeoutMs = 5000
)

func main() {
	jwtSecret := jwtSecretFromEnv()
	adminKey := os.Getenv("ADMIN_API_KEY")
	if adminKey == "" {
		log.Println("WARNING: ADMIN_API_KEY not set — admin endpoints are disabled")
	}
	paymentCfg := service.PaymentConfig{
		PublicKey:       os.Getenv("WOMPI_PUBLIC_KEY"),
		IntegritySecret: os.Getenv("WOMPI_INTEGRITY_SECRET"),
		EventSecret:     os.Getenv("WOMPI_EVENT_SECRET"),
		BaseURL:         os.Getenv("PUBLIC_BASE_URL"),
	}
	if !service.PaymentEnabled(paymentCfg) {
		log.Println("WARNING: WOMPI_* not fully set — payments are disabled (PUBLIC_BASE_URL is optional)")
	}

	googleClientID := os.Getenv("GOOGLE_CLIENT_ID")
	if googleClientID == "" {
		log.Println("WARNING: GOOGLE_CLIENT_ID not set — Google login is disabled")
	}

	// auto-cancel of stale unpaid orders (payment is manual — see MANUAL_PAYMENTS_PLAN).
	// Two TTLs by payment channel: Wompi orders pay immediately (short hold);
	// manual WhatsApp orders get a longer window to coordinate payment.
	holdMinutes := 120
	if v := os.Getenv("ORDER_HOLD_MINUTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			holdMinutes = n
		} else {
			log.Printf("WARNING: ORDER_HOLD_MINUTES=%q invalid — using default 120", v)
		}
	}
	holdManualMinutes := 1440
	if v := os.Getenv("ORDER_HOLD_MINUTES_MANUAL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			holdManualMinutes = n
		} else {
			log.Printf("WARNING: ORDER_HOLD_MINUTES_MANUAL=%q invalid — using default 1440", v)
		}
	}

	feePct := 3.1535
	// $700 + IVA 19% = $833 => 83.300 centavos (no 833: ese bug cobraba $8,33)
	feeFixed := 83300
	if v := os.Getenv("GATEWAY_FEE_PCT"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && f < 100 {
			feePct = f
		} else {
			log.Printf("WARNING: GATEWAY_FEE_PCT=%q invalid — using default 3.1535", v)
		}
	}
	if v := os.Getenv("GATEWAY_FEE_FIXED_CENTS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			feeFixed = n
		} else {
			log.Printf("WARNING: GATEWAY_FEE_FIXED_CENTS=%q invalid — using default 83300", v)
		}
	}

	rc := buildRedisClient()
	coffeeStore, userStore, guestCartStore, userCartStore, orderStore, stockStore, waitlistStore := buildStores(rc)

	bus := event.NewBus()

	coffeeService := service.NewCoffeeService(coffeeStore)
	if rc != nil {
		coffeeService = coffeeService.WithCache(rediscache.NewCoffeeCache(rc))
		log.Println("Redis catalog cache enabled")
	}

	// wire cache invalidation from stock events
	bus.Subscribe(event.TopicStockReplenished, func(_ string, p any) {
		if sp, ok := p.(event.StockPayload); ok {
			coffeeService.InvalidateProduct(sp.CoffeeID)
		}
	})
	bus.Subscribe(event.TopicStockDepleted, func(_ string, p any) {
		if sp, ok := p.(event.StockPayload); ok {
			coffeeService.InvalidateProduct(sp.CoffeeID)
		}
	})

	stockService := service.NewStockService(stockStore, coffeeService, bus)
	userService := service.NewUserService(userStore, jwtSecret).WithPublisher(bus)
	cartService := service.NewCartService(guestCartStore, userCartStore, coffeeStore)

	// Correos transaccionales (EMAILS_PLAN): proveedor por EMAIL_PROVIDER,
	// cola bufferizada best-effort. Sin configurar → off (noop).
	mailSender, mailErr := email.SenderFromEnv()
	if mailErr != nil {
		log.Printf("email: %v — desactivados", mailErr)
		mailSender = email.NoopSender{}
	}
	mailQueue := email.NewQueue(mailSender, 32)
	siteURL := os.Getenv("SITE_URL")
	if siteURL == "" {
		siteURL = "https://beardtisan.com"
	}
	waNumber := os.Getenv("WHATSAPP_NUMBER")

	checkoutService := service.NewCheckoutService(userCartStore, coffeeStore, orderStore, userStore).
		WithPublisher(bus).WithCoffeeService(coffeeService).WithGatewayFee(feePct, feeFixed).
		WithMailer(mailQueue, siteURL, waNumber)
	orderService := service.NewOrderService(orderStore).
		WithPublisher(bus).WithCoffeeService(coffeeService).
		WithMailer(mailQueue, waNumber)

	// buildMailer returns *smtp.Sender which may be nil. Wrapping a typed nil in an
	// interface produces a non-nil interface value, causing nil-pointer panics inside
	// the services. Only assign to the interface when the concrete pointer is non-nil.
	var emailSender notification.EmailSender
	if raw := buildMailer(); raw != nil {
		emailSender = raw
	}
	paymentService := service.NewPaymentService(orderStore, userStore, paymentCfg).
		WithMailer(mailQueue, waNumber)
	waitlistService := service.NewWaitlistService(waitlistStore, coffeeStore, emailSender, bus)
	notificationService := service.NewNotificationService(emailSender, orderStore, userStore)

	// stock events → cache invalidation + waitlist
	bus.Subscribe(event.TopicStockRestored, func(_ string, p any) {
		if sp, ok := p.(event.StockPayload); ok {
			if err := waitlistService.NotifyAll(sp.CoffeeID); err != nil {
				log.Printf("waitlist notify error for coffee %s: %v", sp.CoffeeID, err)
			}
		}
	})

	// order events → email notifications
	bus.Subscribe(event.TopicOrderCreated, func(_ string, p any) {
		if op, ok := p.(event.OrderPayload); ok {
			if err := notificationService.OnOrderCreated(op.OrderID, op.UserID); err != nil {
				log.Printf("notification error order.created %s: %v", op.OrderID, err)
			}
		}
	})
	bus.Subscribe(event.TopicOrderShipped, func(_ string, p any) {
		if op, ok := p.(event.OrderPayload); ok {
			if err := notificationService.OnOrderShipped(op.OrderID, op.UserID); err != nil {
				log.Printf("notification error order.shipped %s: %v", op.OrderID, err)
			}
		}
	})
	bus.Subscribe(event.TopicOrderDelivered, func(_ string, p any) {
		if op, ok := p.(event.OrderPayload); ok {
			if err := notificationService.OnOrderDelivered(op.OrderID, op.UserID); err != nil {
				log.Printf("notification error order.delivered %s: %v", op.OrderID, err)
			}
		}
	})
	bus.Subscribe(event.TopicOrderCancelled, func(_ string, p any) {
		if op, ok := p.(event.OrderPayload); ok {
			if err := notificationService.OnOrderCancelled(op.OrderID, op.UserID); err != nil {
				log.Printf("notification error order.cancelled %s: %v", op.OrderID, err)
			}
		}
	})
	// user events → email notifications
	bus.Subscribe(event.TopicUserRegistered, func(_ string, p any) {
		if up, ok := p.(event.UserPayload); ok {
			if err := notificationService.OnUserRegistered(up.Email, up.Name); err != nil {
				log.Printf("notification error user.registered: %v", err)
			}
		}
	})

	deps := routes.Deps{
		Health:   handler.NewHealthHandler(),
		Coffee:   handler.NewCoffeeHandler(coffeeService),
		Auth:     handler.NewAuthHandler(userService, cartService).WithGoogleClientID(googleClientID),
		User:     handler.NewUserHandler(userService),
		Cart:     handler.NewCartHandler(cartService),
		Checkout: handler.NewCheckoutHandler(checkoutService),
		Order:    handler.NewOrderHandler(orderService),
		Payment:  handler.NewPaymentHandler(paymentService),
		Admin:    handler.NewAdminHandler(stockService, orderService).WithCoffeeService(coffeeService),
		Waitlist: handler.NewWaitlistHandler(waitlistService),
	}

	mux := http.NewServeMux()
	routes.Register(mux, deps,
		middleware.RequireAuth(jwtSecret),
		middleware.OptionalAuth(jwtSecret),
		middleware.RequireAdmin(adminKey),
	)

	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           middleware.CORS(middleware.Logger(mux)),
		ReadHeaderTimeout: time.Duration(readHeaderTimeoutMs) * time.Millisecond,
	}

	// background sweeper: cancels unpaid orders after the hold TTL (0 = disabled per channel)
	if holdMinutes > 0 || holdManualMinutes > 0 {
		sweeper := service.NewOrderSweeper(orderStore, orderService,
			time.Minute*time.Duration(holdMinutes),
			time.Minute*time.Duration(holdManualMinutes),
			5*time.Minute)
		go sweeper.Run(context.Background())
		log.Printf("order hold sweeper enabled — wompi TTL %d min, manual TTL %d min", holdMinutes, holdManualMinutes)
	} else {
		log.Println("order hold sweeper disabled (ORDER_HOLD_MINUTES=0 and ORDER_HOLD_MINUTES_MANUAL=0)")
	}

	log.Printf("listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}

func buildRedisClient() *goredis.Client {
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		return nil
	}
	addr := strings.TrimPrefix(redisURL, "redis://")
	return redistore.NewClient(addr)
}

func buildStores(rc *goredis.Client) (store.CoffeeStore, store.UserStore, store.CartStore, store.CartStore, store.OrderStore, store.StockStore, store.WaitlistStore) {
	dsn := os.Getenv("DATABASE_URL")

	if dsn == "" {
		log.Println("DATABASE_URL not set — using in-memory store")
		mem := memorystore.NewCartStore()
		return memorystore.NewCoffeeStore(), memorystore.NewUserStore(), mem, mem,
			memorystore.NewOrderStore(), memorystore.NewStockStore(), memorystore.NewWaitlistStore()
	}

	database, err := db.Connect(dsn)
	if err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	if err := db.RunMigrations(database, "migrations"); err != nil {
		log.Fatalf("run migrations: %v", err)
	}
	log.Println("connected to PostgreSQL")

	var guestCart store.CartStore
	if rc != nil {
		guestCart = redistore.NewCartStore(rc)
		log.Println("connected to Redis (guest carts)")
	} else {
		log.Println("REDIS_URL not set — using in-memory guest cart store")
		guestCart = memorystore.NewCartStore()
	}

	return pgstore.NewCoffeeStore(database),
		pgstore.NewUserStore(database),
		guestCart,
		pgstore.NewCartStore(database),
		pgstore.NewOrderStore(database),
		pgstore.NewStockStore(database),
		pgstore.NewWaitlistStore(database)
}

func buildMailer() *smtp.Sender {
	host := os.Getenv("SMTP_HOST")
	if host == "" {
		log.Println("SMTP_HOST not set — email notifications disabled")
		return nil
	}
	port, _ := strconv.Atoi(os.Getenv("SMTP_PORT"))
	if port == 0 {
		port = 587
	}
	return smtp.NewSender(host, port, os.Getenv("SMTP_USER"), os.Getenv("SMTP_PASS"), os.Getenv("SMTP_FROM"))
}

func jwtSecretFromEnv() string {
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = "dev-secret-change-in-production"
		log.Println("WARNING: JWT_SECRET not set, using insecure default")
	}
	return secret
}
