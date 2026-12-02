package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"bansos-backend/app/model"
	"bansos-backend/app/repository"
	"bansos-backend/app/service"
	"bansos-backend/config"
	"bansos-backend/helper"
)

const (
	relayShutdownTimeout = 10 * time.Second
)

type userContactAdapter struct {
	repo repository.UserRepository
	db   repository.DBTX
}

func (a *userContactAdapter) GetContact(ctx context.Context, userID int) (string, string, error) {
	u, err := a.repo.FindByID(ctx, a.db, userID)
	if err != nil {
		return "", "", err
	}
	return u.Name, u.Email, nil
}

func startWorker(ctx context.Context, logger *slog.Logger, pool *pgxpool.Pool) (func(), error) {
	mailer, err := helper.NewLogMailer(
		"logs/mail.log",
		time.Duration(config.GetEnvInt("MAILER_DELAY_MS", 1500))*time.Millisecond,
		config.GetEnvInt("MAILER_FAIL_EVERY", 0),
	)
	if err != nil {
		return nil, fmt.Errorf("menyiapkan mailer: %w", err)
	}

	outboxRepo := repository.NewOutboxRepository(pool)
	notifRepo := repository.NewNotificationRepository(pool)
	txManager := repository.NewTxManager(pool)
	
	userRepo := repository.NewUserRepository()
	users := &userContactAdapter{repo: userRepo, db: pool}

	client := asynq.NewClient(config.RedisOpt())

	relay := service.NewOutboxRelay(
		outboxRepo, txManager, client, logger,
		time.Duration(config.GetEnvInt("RELAY_INTERVAL_MS", 1000))*time.Millisecond,
		config.GetEnvInt("RELAY_BATCH", 100),
	)

	worker := service.NewNotificationWorker(
		users,
		notifRepo, txManager, mailer, logger,
	)

	mux := asynq.NewServeMux()
	mux.HandleFunc(model.TaskSendNotification, worker.HandleSend)

	srv := config.NewWorkerServer(logger)
	if err := srv.Start(mux); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("menyalakan worker: %w", err)
	}

	workerCtx, cancelWorker := context.WithCancel(ctx)

	relayDone := make(chan struct{})
	go func() {
		relay.Run(workerCtx)
		close(relayDone)
	}()

	logger.Info("worker berjalan")

	return sync.OnceFunc(func() {
		cancelWorker()
		select {
		case <-relayDone:
			logger.Info("outbox relay berhenti")
		case <-time.After(relayShutdownTimeout):
			logger.Warn("outbox relay tidak berhenti tepat waktu",
				slog.Duration("timeout", relayShutdownTimeout))
		}

		srv.Shutdown()

		if err := client.Close(); err != nil {
			logger.Warn("gagal menutup asynq client",
				slog.String("error", err.Error()))
		}
	}), nil
}