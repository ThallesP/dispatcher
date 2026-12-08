package withdraw

import (
	"net/http"
	"slices"

	"go.laravel.com/web"

	"github.com/robfig/cron/v3"

	"dispatcher/actions"
	"dispatcher/railway"
	"dispatcher/services"
)

func Settings(r *web.Request) *web.Response {
	settings, err := actions.AutoWithdrawSettings(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(settings)
}

type accountsResponse struct {
	AvailableBalance int64                       `json:"availableBalance"`
	MinimumBalance   int64                       `json:"minimumBalance"`
	Accounts         []railway.WithdrawalAccount `json:"accounts"`
}

func Accounts(r *web.Request) *web.Response {
	token, customerID, err := actions.WorkspaceCustomer(r)
	if err != nil {
		return web.Abortf(http.StatusBadGateway, "%v", err)
	}
	railwayClient := services.From(r).Railway
	balanceCents, err := railwayClient.AvailableBalanceCents(r, token, customerID)
	if err != nil {
		return web.Abortf(http.StatusBadGateway, "%v", err)
	}
	accounts, err := railwayClient.WithdrawalAccounts(r, token, customerID)
	if err != nil {
		return web.Abortf(http.StatusBadGateway, "%v", err)
	}

	return web.JSON(accountsResponse{
		AvailableBalance: balanceCents,
		MinimumBalance:   railway.WithdrawMinimumCents,
		Accounts:         accounts,
	})
}

func UpdateSettings(r *web.Request) *web.Response {
	input, err := r.JSON[struct {
		Enabled             bool   `json:"enabled"`
		WithdrawalAccountID string `json:"withdrawalAccountId"`
		Schedule            string `json:"schedule"`
	}]()
	if err != nil {
		return web.Abortf(http.StatusBadRequest, "invalid request body")
	}
	settings, err := actions.AutoWithdrawSettings(r)
	if err != nil {
		return web.Fail(err)
	}

	settings.Enabled = input.Enabled
	if input.Schedule != "" {
		if _, err := cron.ParseStandard(input.Schedule); err != nil {
			return web.Abortf(http.StatusBadRequest, "invalid schedule: %v", err)
		}
		settings.Schedule = input.Schedule
	}
	if input.Enabled {
		if input.WithdrawalAccountID == "" {
			return web.Abortf(http.StatusBadRequest, "withdrawalAccountId is required to enable auto-withdraw")
		}
		token, customerID, err := actions.WorkspaceCustomer(r)
		if err != nil {
			return web.Abortf(http.StatusBadGateway, "%v", err)
		}
		accounts, err := services.From(r).Railway.WithdrawalAccounts(r, token, customerID)
		if err != nil {
			return web.Abortf(http.StatusBadGateway, "%v", err)
		}
		if !slices.ContainsFunc(accounts, func(a railway.WithdrawalAccount) bool { return a.ID == input.WithdrawalAccountID }) {
			return web.Abortf(http.StatusBadRequest, "unknown withdrawal account")
		}
		settings.WithdrawalAccountID = input.WithdrawalAccountID
	}

	if err := actions.SaveAutoWithdrawSettings(r, settings); err != nil {
		return web.Fail(err)
	}
	if input.Enabled {
		r.Background(actions.RunAutoWithdraw)
	}

	return web.JSON(settings)
}
