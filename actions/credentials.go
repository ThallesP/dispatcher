package actions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"dispatcher/models"
	"dispatcher/railway"
	"dispatcher/services"
)

func Credentials(ctx context.Context) (models.RailwayCredentials, error) {
	return model.Query[models.RailwayCredentials]().First(ctx)
}

func LoadOrCreateCredentials(ctx context.Context) (models.RailwayCredentials, error) {
	creds, err := Credentials(ctx)
	if err == nil {
		return creds, nil
	}
	if !db.IsNotFound(err) {
		return models.RailwayCredentials{}, fmt.Errorf("load Railway OAuth credentials: %w", err)
	}

	registered, err := services.From(ctx).Railway.Register(ctx)
	if err != nil {
		return models.RailwayCredentials{}, err
	}
	creds = models.RailwayCredentials{
		ClientID:     registered.ID,
		ClientSecret: registered.Secret,
		CreatedAt:    date.Now(ctx),
	}
	if err := model.Create(ctx, &creds); err != nil {
		return models.RailwayCredentials{}, fmt.Errorf("save Railway OAuth credentials: %w", err)
	}

	return creds, nil
}

func SaveToken(ctx context.Context, creds *models.RailwayCredentials, token railway.Token) error {
	values := db.Values{
		"access_token":     token.AccessToken,
		"token_expires_at": token.ExpiresAt(date.Now(ctx)),
	}
	if token.RefreshToken != "" {
		values["refresh_token"] = token.RefreshToken
	}

	return model.Update(ctx, creds, values)
}

func ForgetRejectedClient(ctx context.Context, creds models.RailwayCredentials, err error) bool {
	if !railway.IsInvalidClient(err) {
		return false
	}

	if _, err := model.Query[models.RailwayCredentials]().WhereEq("client_id", creds.ClientID).Delete(ctx); err != nil {
		slog.ErrorContext(ctx, "Could not forget the rejected Railway OAuth client.", "error", err)
		return false
	}

	return true
}

func WorkspaceToken(ctx context.Context) (string, error) {
	creds, err := Credentials(ctx)
	if err != nil {
		return "", fmt.Errorf("load railway credentials: %w", err)
	}
	if creds.AccessToken != "" && date.Now(ctx).Before(creds.TokenExpiresAt.Add(-time.Minute)) {
		return creds.AccessToken, nil
	}
	if creds.RefreshToken == "" {
		return "", errors.New("no token stored, complete login at /api/auth/redirect")
	}

	token, err := services.From(ctx).Railway.Refresh(ctx, creds.OAuthClient(), creds.RefreshToken)
	if err != nil {
		return "", err
	}
	if err := SaveToken(ctx, &creds, token); err != nil {
		return "", err
	}

	return token.AccessToken, nil
}

func WorkspaceCustomer(ctx context.Context) (token, customerID string, err error) {
	token, err = WorkspaceToken(ctx)
	if err != nil {
		return "", "", err
	}

	railwayClient := services.From(ctx).Railway
	workspaceID, err := railwayClient.WorkspaceID(ctx, token)
	if err != nil {
		return "", "", err
	}
	customerID, err = railwayClient.CustomerID(ctx, token, workspaceID)
	if err != nil {
		return "", "", err
	}

	return token, customerID, nil
}
