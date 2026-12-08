package railway

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/httpclient"
)

func query(ctx context.Context, endpoint, accessToken, document string, variables map[string]any, out any) error {
	res, err := httpclient.Timeout(requestTimeout).
		Token(accessToken).
		JSON(map[string]any{"query": document, "variables": variables}).
		Post(ctx, endpoint)
	if err != nil {
		return err
	}
	if !res.Successful() {
		return fmt.Errorf("railway graphql: %d: %s", res.Status, preview(res))
	}

	envelope, err := res.JSON[struct {
		Data   jsontext.Value `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}]()
	if err != nil {
		return err
	}
	if len(envelope.Errors) > 0 {
		return fmt.Errorf("railway graphql: %s", envelope.Errors[0].Message)
	}

	return json.Unmarshal(envelope.Data, out)
}

type User struct {
	ID         string `json:"id"`
	Avatar     string `json:"avatar"`
	Email      string `json:"email"`
	Name       string `json:"name"`
	Workspaces []struct {
		ID string `json:"id"`
	} `json:"workspaces"`
}

func (c *Client) User(ctx context.Context, accessToken string) (User, error) {
	var data struct {
		Project struct {
			WorkspaceID string `json:"workspaceId"`
		} `json:"project"`
		Me User `json:"me"`
	}
	document := "query ($id: String!) { project(id: $id) { workspaceId } me { id avatar email name workspaces { id } } }"
	if err := query(ctx, graphQLURL, accessToken, document, map[string]any{"id": c.ProjectID}, &data); err != nil {
		return User{}, err
	}

	for _, workspace := range data.Me.Workspaces {
		if workspace.ID != "" && workspace.ID == data.Project.WorkspaceID {
			return data.Me, nil
		}
	}

	return User{}, fmt.Errorf("no access to the workspace owning project %s", c.ProjectID)
}

func (c *Client) WorkspaceID(ctx context.Context, accessToken string) (string, error) {
	var data struct {
		Project struct {
			WorkspaceID string `json:"workspaceId"`
		} `json:"project"`
	}
	document := "query ($id: String!) { project(id: $id) { workspaceId } }"
	if err := query(ctx, graphQLURL, accessToken, document, map[string]any{"id": c.ProjectID}, &data); err != nil {
		return "", err
	}
	if data.Project.WorkspaceID == "" {
		return "", fmt.Errorf("project %s has no workspace", c.ProjectID)
	}

	return data.Project.WorkspaceID, nil
}

type Template struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Code   string `json:"code"`
	Status string `json:"status"`
}

func (t Template) IsPublished() bool {
	return t.Status == "PUBLISHED"
}

func (c *Client) Templates(ctx context.Context, accessToken, workspaceID string) ([]Template, error) {
	var data struct {
		WorkspaceTemplates struct {
			Edges []struct {
				Node Template `json:"node"`
			} `json:"edges"`
		} `json:"workspaceTemplates"`
	}
	document := `query ($workspaceId: String!) {
  workspaceTemplates(workspaceId: $workspaceId) {
    edges {
      node {
        id
        name
        code
        status
      }
    }
  }
}`
	if err := query(ctx, graphQLURL, accessToken, document, map[string]any{"workspaceId": workspaceID}, &data); err != nil {
		return nil, err
	}

	templates := make([]Template, 0, len(data.WorkspaceTemplates.Edges))
	for _, edge := range data.WorkspaceTemplates.Edges {
		templates = append(templates, edge.Node)
	}

	return templates, nil
}

type TemplateMetrics struct {
	TotalDeployments        int64   `json:"totalDeployments"`
	ActiveDeployments       int64   `json:"activeDeployments"`
	DeploymentsLast90Days   int64   `json:"deploymentsLast90Days"`
	TotalEarnings           float64 `json:"totalEarnings"`
	EarningsLast90Days      float64 `json:"earningsLast90Days"`
	EarningsLast30Days      float64 `json:"earningsLast30Days"`
	TemplateHealth          float64 `json:"templateHealth"`
	SupportHealth           float64 `json:"supportHealth"`
	EligibleForSupportBonus bool    `json:"eligibleForSupportBonus"`
}

const TemplateMetricsQuery = `query templateMetrics($id: String!) {
  templateMetrics(id: $id) {
      totalDeployments
      activeDeployments
      deploymentsLast90Days
      totalEarnings
      earningsLast90Days
      earningsLast30Days
      templateHealth
      supportHealth
      eligibleForSupportBonus
  }
}`

func (c *Client) TemplateMetrics(ctx context.Context, accessToken string, templateIDs []string) (map[string]TemplateMetrics, error) {
	metricsByTemplate := make(map[string]TemplateMetrics, len(templateIDs))
	for _, templateID := range templateIDs {
		var data struct {
			Metrics TemplateMetrics `json:"templateMetrics"`
		}
		err := query(ctx, graphQLInternalURL+"?q=templateMetrics", accessToken, TemplateMetricsQuery, map[string]any{"id": templateID}, &data)
		if err != nil {
			return nil, fmt.Errorf("template metrics for %s: %w", templateID, err)
		}
		metricsByTemplate[templateID] = data.Metrics
	}

	return metricsByTemplate, nil
}

func (c *Client) CustomerID(ctx context.Context, accessToken, workspaceID string) (string, error) {
	var data struct {
		Me struct {
			Workspaces []struct {
				ID       string `json:"id"`
				Customer struct {
					ID string `json:"id"`
				} `json:"customer"`
			} `json:"workspaces"`
		} `json:"me"`
	}
	document := "query { me { workspaces { id customer { id } } } }"
	if err := query(ctx, graphQLV2InternalURL, accessToken, document, nil, &data); err != nil {
		return "", err
	}

	for _, workspace := range data.Me.Workspaces {
		if workspace.ID != workspaceID {
			continue
		}
		if workspace.Customer.ID == "" {
			return "", fmt.Errorf("workspace %s has no billing customer", workspaceID)
		}
		return workspace.Customer.ID, nil
	}

	return "", fmt.Errorf("workspace %s not found for user", workspaceID)
}

type WithdrawalAccount struct {
	ID            string `json:"id"`
	Platform      string `json:"platform"`
	StripeConnect struct {
		HasOnboarded   bool   `json:"hasOnboarded"`
		NeedsAttention bool   `json:"needsAttention"`
		BankLast4      string `json:"bankLast4"`
		CardLast4      string `json:"cardLast4"`
	} `json:"stripeConnectInfo"`
}

func (c *Client) WithdrawalAccounts(ctx context.Context, accessToken, customerID string) ([]WithdrawalAccount, error) {
	var data struct {
		Accounts []WithdrawalAccount `json:"withdrawalAccountsV2"`
	}
	document := `query ($customerId: String!) {
  withdrawalAccountsV2(customerId: $customerId) {
    id
    platform
    stripeConnectInfo {
      hasOnboarded
      needsAttention
      bankLast4
      cardLast4
    }
  }
}`
	if err := query(ctx, graphQLInternalURL, accessToken, document, map[string]any{"customerId": customerID}, &data); err != nil {
		return nil, err
	}

	return data.Accounts, nil
}

func (c *Client) AvailableBalanceCents(ctx context.Context, accessToken, customerID string) (int64, error) {
	var data struct {
		Balance int64 `json:"withdrawalAvailableBalance"`
	}
	document := "query ($customerId: String!) { withdrawalAvailableBalance(customerId: $customerId) }"
	err := query(ctx, graphQLInternalURL, accessToken, document, map[string]any{"customerId": customerID}, &data)

	return data.Balance, err
}

func (c *Client) PendingWithdrawalCount(ctx context.Context, accessToken, customerID string) (int, error) {
	var data struct {
		Withdrawals []struct {
			ID string `json:"id"`
		} `json:"withdrawals"`
	}
	document := "query ($customerId: String!, $status: WithdrawalStatusType) { withdrawals(customerId: $customerId, status: $status) { id } }"
	err := query(ctx, graphQLInternalURL, accessToken, document, map[string]any{"customerId": customerID, "status": "PENDING"}, &data)

	return len(data.Withdrawals), err
}

func (c *Client) CreateCashWithdrawal(ctx context.Context, accessToken, customerID, accountID string, amountCents int64) error {
	var data struct {
		OK bool `json:"withdrawalToCashCreate"`
	}
	document := "mutation ($input: WithdrawalRequestInput!) { withdrawalToCashCreate(input: $input) }"
	input := map[string]any{
		"customerId":          customerID,
		"amount":              amountCents,
		"withdrawalAccountId": accountID,
	}
	if err := query(ctx, graphQLInternalURL, accessToken, document, map[string]any{"input": input}, &data); err != nil {
		return err
	}
	if !data.OK {
		return errors.New("withdrawalToCashCreate returned false")
	}

	return nil
}

type PayoutRecord struct {
	Typename  string    `json:"__typename"`
	ID        string    `json:"id"`
	Amount    int64     `json:"amount"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	Account   struct {
		ID            string `json:"id"`
		Platform      string `json:"platform"`
		StripeConnect struct {
			BankLast4 string `json:"bankLast4"`
			CardLast4 string `json:"cardLast4"`
		} `json:"stripeConnectInfo"`
	} `json:"withdrawalAccount"`
}

func (r PayoutRecord) IsCredit() bool {
	return r.Typename == "CreditWithdrawalInfo"
}

func (c *Client) PayoutHistory(ctx context.Context, accessToken, customerID string) (records []PayoutRecord, truncated bool, err error) {
	document := `query unifiedWithdrawalsV2($first: Int, $after: String, $customerId: String!) {
  unifiedWithdrawalsV2(first: $first, after: $after, customerId: $customerId) {
    pageInfo {
      hasNextPage
      endCursor
    }
    edges {
      node {
        __typename
        ... on Withdrawal {
          id
          amount
          status
          createdAt
          withdrawalAccount {
            id
            platform
            stripeConnectInfo {
              bankLast4
              cardLast4
            }
          }
        }
        ... on CreditWithdrawalInfo {
          amount
          createdAt
        }
      }
    }
  }
}`
	after := ""
	for range maxPayoutPages {
		var data struct {
			Connection struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Edges []struct {
					Node PayoutRecord `json:"node"`
				} `json:"edges"`
			} `json:"unifiedWithdrawalsV2"`
		}
		variables := map[string]any{"first": payoutPageSize, "after": after, "customerId": customerID}
		if err := query(ctx, graphQLInternalURL+"?q=unifiedWithdrawalsV2", accessToken, document, variables, &data); err != nil {
			return nil, false, err
		}
		for _, edge := range data.Connection.Edges {
			records = append(records, edge.Node)
		}

		pageInfo := data.Connection.PageInfo
		if !pageInfo.HasNextPage || pageInfo.EndCursor == "" {
			return records, false, nil
		}
		after = pageInfo.EndCursor
	}

	return records, true, nil
}
