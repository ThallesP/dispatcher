package railway

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"go.laravel.com/httpclient"
)

const (
	WithdrawMinimumCents = int64(10000)
	payoutPageSize       = 100
	maxPayoutPages       = 20
	requestTimeout       = 10 * time.Second

	authorizeURL         = "https://backboard.railway.com/oauth/auth"
	tokenURL             = "https://backboard.railway.com/oauth/token"
	graphQLURL           = "https://backboard.railway.com/graphql/v2"
	graphQLV2InternalURL = "https://backboard.railway.com/graphql/v2/internal"
	graphQLInternalURL   = "https://backboard.railway.com/graphql/internal"
)

type Client struct {
	CallbackURL string
	ProjectID   string
}

type OAuthClient struct {
	ID     string
	Secret string
}

type Token struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

func (t Token) ExpiresAt(now time.Time) time.Time {
	return now.Add(time.Duration(t.ExpiresIn) * time.Second)
}

type TokenError struct {
	Status int    `json:"-"`
	Body   string `json:"-"`
	Code   string `json:"error"`
}

func (e *TokenError) Error() string {
	return fmt.Sprintf("railway oauth token: %d: %s", e.Status, e.Body)
}

func IsInvalidClient(err error) bool {
	tokenErr, ok := errors.AsType[*TokenError](err)
	return ok && tokenErr.Code == "invalid_client"
}

func (c *Client) Register(ctx context.Context) (OAuthClient, error) {
	res, err := httpclient.Timeout(requestTimeout).JSON(map[string]any{
		"client_name":                "dispatcher",
		"application_type":           "web",
		"redirect_uris":              []string{c.CallbackURL},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "client_secret_basic",
	}).Post(ctx, "https://backboard.railway.com/oauth/register")
	if err != nil {
		return OAuthClient{}, err
	}
	if !res.Successful() {
		return OAuthClient{}, fmt.Errorf("railway oauth register: %d: %s", res.Status, preview(res))
	}

	registered, err := res.JSON[struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}]()
	if err != nil {
		return OAuthClient{}, err
	}
	if registered.ClientID == "" || registered.ClientSecret == "" {
		return OAuthClient{}, errors.New("railway oauth register: response missing client credentials")
	}

	return OAuthClient{ID: registered.ClientID, Secret: registered.ClientSecret}, nil
}

func (c *Client) AuthorizationURL(clientID, state string) string {
	values := url.Values{
		"response_type": {"code"},
		"client_id":     {clientID},
		"redirect_uri":  {c.CallbackURL},
		"scope":         {"openid profile email offline_access workspace:admin"},
		"prompt":        {"consent"},
		"state":         {state},
	}

	return authorizeURL + "?" + values.Encode()
}

func (c *Client) ExchangeCode(ctx context.Context, oauth OAuthClient, code string) (Token, error) {
	return requestToken(ctx, oauth, url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {c.CallbackURL},
	})
}

func (c *Client) Refresh(ctx context.Context, oauth OAuthClient, refreshToken string) (Token, error) {
	return requestToken(ctx, oauth, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
}

func requestToken(ctx context.Context, oauth OAuthClient, form url.Values) (Token, error) {
	res, err := httpclient.Timeout(requestTimeout).
		BasicAuth(url.QueryEscape(oauth.ID), url.QueryEscape(oauth.Secret)).
		Form(form).
		Post(ctx, tokenURL)
	if err != nil {
		return Token{}, err
	}
	if !res.Successful() {
		tokenErr, _ := res.JSON[TokenError]()
		tokenErr.Status = res.Status
		tokenErr.Body = preview(res)
		return Token{}, &tokenErr
	}

	token, err := res.JSON[Token]()
	if err != nil {
		return Token{}, err
	}
	if token.AccessToken == "" {
		return Token{}, errors.New("railway oauth token: response missing access_token")
	}

	return token, nil
}

func preview(res *httpclient.Response) string {
	body := res.Text()
	if len(body) > 4096 {
		return body[:4096]
	}

	return body
}
