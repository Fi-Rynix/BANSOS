package service

import (
	"context"
	"errors"

	"bansos-backend/app/repository"
)

type userContactFetcher struct {
	users repository.UserRepository
	db    repository.DBTX
}

func NewUserContactFetcher(users repository.UserRepository, db repository.DBTX) UserContactFetcher {
	return &userContactFetcher{users: users, db: db}
}

func (f *userContactFetcher) GetContact(ctx context.Context, userID int) (string, string, error) {
	user, err := f.users.FindByID(ctx, f.db, userID)
	if errors.Is(err, repository.ErrUserNotFound) {
		return "", "", repository.ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	return user.Name, user.Email, nil
}
