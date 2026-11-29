package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/mux"
	"golang.org/x/time/rate"

	"go-microservice/handlers"
	"go-microservice/metrics"
	"go-microservice/services"
	"go-microservice/utils"
)

const (
	requestsPerSecond = 1000
	requestBurst      = 5000
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(ctx, logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	useTLS, err := strconv.ParseBool(envOr("S3_TLS", "false"))
	if err != nil {
		return errors.New("S3_TLS must be true or false")
	}
	integration, err := services.NewIntegrationService(services.S3Config{
		Endpoint:   envOr("S3_ENDPOINT", "127.0.0.1:9000"),
		Bucket:     envOr("S3_BUCKET", "user-events"),
		Region:     envOr("S3_REGION", "us-east-1"),
		AccessKey:  envOr("S3_ACCESS_KEY", "users-local"),
		SecretKey:  envOr("S3_SECRET_KEY", "users-local-password"),
		Secure:     useTLS,
		WebhookURL: os.Getenv("NOTIFICATION_WEBHOOK_URL"),
	})
	if err != nil {
		return err
	}
	startup, cancelStartup := context.WithTimeout(ctx, 10*time.Second)
	err = integration.EnsureBucket(startup)
	cancelStartup()
	if err != nil {
		return err
	}

	m := metrics.New()
	workers := utils.NewWorkerPool(4, 512)
	events := utils.NewEventDispatcher(workers, integration, m, logger)
	users := handlers.NewUserHandler(services.NewUserService(), events.Publish, events.ReportError)
	integrationHandler := handlers.NewIntegrationHandler(integration, events.ReportError)
	limiter := rate.NewLimiter(requestsPerSecond, requestBurst)

	server := &http.Server{
		Addr:              envOr("HTTP_ADDR", ":8080"),
		Handler:           newRouter(users, integrationHandler.Status, m, limiter),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	serverError := make(chan error, 1)
	go func() {
		logger.Info("http server starting", "addr", server.Addr, "rate", requestsPerSecond, "burst", requestBurst)
		serverError <- server.ListenAndServe()
	}()

	select {
	case err = <-serverError:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = server.Shutdown(shutdown)
		cancel()
		if err != nil {
			_ = server.Close()
		}
	}

	drain, cancelDrain := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancelDrain()
	return errors.Join(err, workers.Drain(drain))
}

type routeMethod struct {
	method  string
	handler http.HandlerFunc
}

func newRouter(users *handlers.UserHandler, integrationStatus http.HandlerFunc, m *metrics.Metrics, limiter *rate.Limiter) *mux.Router {
	router := mux.NewRouter().SkipClean(true)
	api := func(endpoint string, handler http.Handler) http.Handler {
		return m.ObserveHTTP(endpoint, utils.RateLimit(limiter, handler))
	}
	mount := func(path string, methods ...routeMethod) {
		allowed := make([]string, 0, len(methods))
		for _, method := range methods {
			allowed = append(allowed, method.method)
			router.Handle(path, api(path, method.handler)).Methods(method.method)
		}
		allow := strings.Join(allowed, ", ")
		router.Handle(path, api(path, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", allow)
			utils.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		})))
	}
	mount("/api/users",
		routeMethod{http.MethodGet, users.List},
		routeMethod{http.MethodPost, users.Create})
	mount("/api/users/{id}",
		routeMethod{http.MethodGet, users.Get},
		routeMethod{http.MethodPut, users.Update},
		routeMethod{http.MethodDelete, users.Delete})
	mount("/api/integration/status", routeMethod{http.MethodGet, integrationStatus})

	router.Handle("/metrics", m.Handler()).Methods(http.MethodGet)
	router.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		utils.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}).Methods(http.MethodGet)
	router.NotFoundHandler = api("unmatched", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		utils.WriteError(w, http.StatusNotFound, "route not found")
	}))
	router.MethodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Allow", http.MethodGet)
		utils.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	})
	return router
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
