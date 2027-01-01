// 通知コマンドの起動。出荷遅延と与信超過を管理者にメールで知らせて 1 回終了する。
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"example.com/order-inventory-saas/internal/notify"
	"example.com/order-inventory-saas/internal/platform"
)

func main() {
	if err := run(); err != nil {
		slog.Error("通知の実行に失敗した", "error", err)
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

	db, err := platform.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer db.Close()

	svc := notify.NewService(notify.NewPostgresStore(db), notify.NewMailerFromEnv(), nil)
	result, err := svc.Run(ctx)
	if err != nil {
		return err
	}
	slog.Info("通知を実行した",
		"sent", result.Sent,
		"delayed_shipments", result.DelayedShipments,
		"credit_exceeded_customers", result.CreditExceededCustomers,
	)
	return nil
}
