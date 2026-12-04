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
	expiryRepo := repository.NewExpiryRepository()
	txManager := repository.NewTxManager(pool)
	users := service.NewUserContactFetcher(repository.NewUserRepository(), pool)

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
	expiryWorker := service.NewExpiryWorker(txManager, expiryRepo, logger)

	mux := asynq.NewServeMux()
	mux.HandleFunc(model.TaskSendNotification, worker.HandleSend)
	mux.HandleFunc(service.TaskExpireBatch, expiryWorker.HandleExpireBatch)

	srv := config.NewWorkerServer(logger)
	if err := srv.Start(mux); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("menyalakan worker: %w", err)
	}

	scheduler := asynq.NewScheduler(config.RedisOpt(), &asynq.SchedulerOpts{})
	entryID, err := scheduler.Register("@every 1m", asynq.NewTask(service.TaskExpireBatch, nil))
	if err != nil {
		srv.Shutdown()
		_ = client.Close()
		return nil, fmt.Errorf("mendaftarkan scheduler: %w", err)
	}
	if err := scheduler.Start(); err != nil {
		srv.Shutdown()
		_ = client.Close()
		return nil, fmt.Errorf("menyalakan scheduler: %w", err)
	}
	logger.Info("scheduler berjalan", slog.String("entry_id", entryID))

	workerCtx, cancelWorker := context.WithCancel(ctx)

	relayDone := make(chan struct{})
	go func() {
		relay.Run(workerCtx)
		close(relayDone)
	}()

	logger.Info("worker berjalan")

	return sync.OnceFunc(func() {
		schedulerDone := make(chan struct{})
		go func() {
			scheduler.Shutdown()
			close(schedulerDone)
		}()
		select {
		case <-schedulerDone:
			logger.Info("scheduler berhenti")
		case <-time.After(relayShutdownTimeout):
			logger.Warn("scheduler tidak berhenti tepat waktu",
				slog.Duration("timeout", relayShutdownTimeout))
		}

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