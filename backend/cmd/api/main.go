// API の起動。ここでは、環境変数の読み込み、依存の組み立て、HTTP サーバーの起動だけを行う。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/billing"
	"example.com/order-inventory-saas/internal/bootstrap"
	"example.com/order-inventory-saas/internal/customer"
	"example.com/order-inventory-saas/internal/dashboard"
	"example.com/order-inventory-saas/internal/httpapi"
	"example.com/order-inventory-saas/internal/inventory"
	"example.com/order-inventory-saas/internal/order"
	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/product"
	"example.com/order-inventory-saas/internal/shipping"
	"example.com/order-inventory-saas/internal/tenant"
	"example.com/order-inventory-saas/internal/user"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API の起動に失敗した", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dsn := os.Getenv("DATABASE_DSN")
	if dsn == "" {
		return errors.New("DATABASE_DSN が空")
	}
	adminEmail := user.NormalizeEmail(os.Getenv("INITIAL_ADMIN_EMAIL"))
	if adminEmail == "" {
		return errors.New("INITIAL_ADMIN_EMAIL が空")
	}
	tenantName := os.Getenv("INITIAL_TENANT_NAME")
	if strings.TrimSpace(tenantName) == "" {
		tenantName = "デモテナント"
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	db, err := platform.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := db.Migrate(ctx); err != nil {
		return fmt.Errorf("マイグレーションに失敗した: %w", err)
	}

	tenantStore := tenant.NewPostgresStore(db)
	userStore := user.NewPostgresStore(db)
	auditStore := audit.NewPostgresStore(db)

	if err := bootstrap.EnsureInitial(ctx, bootstrap.Stores{
		Tenants: tenantStore,
		Users:   userStore,
	}, bootstrap.Initial{
		TenantName:       tenantName,
		AdminEmail:       adminEmail,
		AdminDisplayName: os.Getenv("INITIAL_ADMIN_DISPLAY_NAME"),
	}); err != nil {
		return fmt.Errorf("初期データの用意に失敗した: %w", err)
	}

	handler := httpapi.NewHandler(httpapi.Deps{
		Users:     user.NewService(userStore),
		Customers: customer.NewService(customer.NewPostgresStore(db)),
		Products:  product.NewService(product.NewPostgresStore(db)),
		Inventory: inventory.NewService(inventory.NewPostgresStore(db)),
		Orders:    order.NewService(order.NewPostgresStore(db)),
		Shipments: shipping.NewService(shipping.NewPostgresStore(db)),
		Billing:   billing.NewService(billing.NewPostgresStore(db)),
		Dashboard: dashboard.NewService(dashboard.NewPostgresStore(db), time.Now),
		Audit:     auditStore,
		DevEmail:  user.NormalizeEmail(os.Getenv("AUTH_DEV_EMAIL")),
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	slog.Info("API を起動した", "port", port)

	select {
	case <-ctx.Done():
	case err := <-errCh:
		return fmt.Errorf("サーバーが止まった: %w", err)
	}

	// ECS はタスクを止めるとき SIGTERM を送る。猶予のうちに送り切る。
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(c); err != nil {
		return fmt.Errorf("サーバーの終了に失敗した: %w", err)
	}
	return nil
}
