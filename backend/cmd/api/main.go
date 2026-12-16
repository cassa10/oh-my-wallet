package main

import (
	"context"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/crypto"
	apihttp "github.com/cassa10/oh-my-wallet/backend/internal/adapter/http"
	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/postgres"
	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/argentinadatos"
	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/bluelytics"
	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/dolarapi"
	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/httpx"
	"github.com/cassa10/oh-my-wallet/backend/internal/adapter/provider/mock"
	"github.com/cassa10/oh-my-wallet/backend/internal/domain"
	"github.com/cassa10/oh-my-wallet/backend/internal/usecase"
)

func newMux(p *usecase.Portfolio) chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Logger, middleware.Recoverer)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	apihttp.Mount(r, p)
	return r
}

func main() {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("DATABASE_URL is required, e.g. postgres://user:password@localhost:5432/omw?sslmode=disable")
	}
	// Fail fast on a bad key instead of at the first encrypted write.
	cipher, err := crypto.New(os.Getenv("OMW_ENC_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	fxMode, err := parseFXProviders(os.Getenv("OMW_FX_PROVIDERS"))
	if err != nil {
		log.Fatalf("OMW_FX_PROVIDERS: %v", err)
	}
	fxInterval, err := parseFXInterval(os.Getenv("OMW_FX_INTERVAL"))
	if err != nil {
		log.Fatalf("OMW_FX_INTERVAL: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	pool, err := postgres.Open(context.Background(), url)
	if err != nil {
		log.Fatal(err)
	}
	if err := postgres.Migrate(context.Background(), pool); err != nil {
		log.Fatal(err)
	}

	// The job runs only here, never on a request. main waits for it before closing the pool.
	jobDone := make(chan struct{})
	go func() {
		defer close(jobDone)
		defer func() {
			if r := recover(); r != nil {
				log.Printf("fx job panic: %v", r)
			}
		}()
		if job := newFXJob(fxMode, fxInterval, postgres.NewFXRateRepo(pool)); job != nil {
			job.Run(ctx)
		}
	}()

	portfolio := &usecase.Portfolio{
		Platforms:    postgres.NewPlatformRepo(pool, cipher),
		Assets:       postgres.NewAssetRepo(pool),
		Transactions: postgres.NewTransactionRepo(pool, cipher),
		Prices:       postgres.NewPriceRepo(pool),
		FX:           postgres.NewFXRateRepo(pool),
		Openings:     postgres.NewOpeningRepo(pool),
	}
	srv := &http.Server{
		Addr: ":8080", Handler: newMux(portfolio),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	srvErr := make(chan error, 1)
	go func() { srvErr <- srv.ListenAndServe() }()
	select {
	case err := <-srvErr: // failed to listen: Shutdown was never called
		log.Fatal(err)
	case <-ctx.Done():
		stop() // a second Ctrl+C during shutdown now kills the process
	}
	// Stop HTTP first so no request uses the pool, then wait for the job, then close the pool.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown http: %v", err)
	}
	<-jobDone
	pool.Close()
}

// newFXJob returns nil when the job is off. The real chain is dolarapi, bluelytics, then argentinadatos.
func newFXJob(mode string, interval time.Duration, repo domain.FXRateRepo) *usecase.FXJob {
	var providers []domain.FXProvider
	switch mode {
	case "off":
		log.Print("fx job disabled")
		return nil
	case "mock":
		providers = []domain.FXProvider{mock.New()}
	case "real":
		client := httpx.New(httpx.Options{})
		providers = []domain.FXProvider{
			dolarapi.New(client, "https://dolarapi.com"),
			bluelytics.New(client, "https://api.bluelytics.com.ar"),
			argentinadatos.New(client, "https://api.argentinadatos.com"),
		}
	}
	kinds := []domain.FXKind{domain.FXOficial, domain.FXMEP, domain.FXCCL, domain.FXCripto, domain.FXBlue}
	return &usecase.FXJob{
		Refresh: func(ctx context.Context) error {
			return usecase.RefreshFX(ctx, providers, repo, kinds)
		},
		Interval: interval,
		Retries:  []time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour},
		Wait:     waitTimer,
		Jitter:   jitter,
	}
}

// waitTimer sleeps d and reports true, or reports false as soon as ctx is canceled.
func waitTimer(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
	return ctx.Err() == nil
}

// jitter adds a random 0 to 10% of d, so retries of several instances do not line up.
func jitter(d time.Duration) time.Duration {
	return d + rand.N(d/10+1) // +1: rand.N panics on 0
}
