package epicgames

import (
	"context"
	"encoding/json"
	"net/url"
)

// AccountLookup is what the account service says about the account behind a
// display name.
type AccountLookup struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	// ExternalAuths has only been seen empty, so it is kept as Epic sends
	// it.
	ExternalAuths json.RawMessage `json:"externalAuths"`
}

// AccountByDisplayName finds the account that has a display name, which is
// how to get the account id [Client.Profile] is asked by.
func (c *Client) AccountByDisplayName(ctx context.Context, s SignIn, displayName string) (AccountLookup, error) {
	var a AccountLookup
	err := c.getJSON(ctx, call{
		service: ServiceAccount,
		name:    "account by display name",
		url:     c.endpoints.Account + "/account/api/public/account/displayName/" + url.PathEscape(displayName),
		auth:    bearer(s),
	}, &a)
	if err != nil {
		return AccountLookup{}, err
	}
	return a, nil
}

// StoreAccount is an account as the store's GraphQL service gives it. For
// the signed-in player's own account every field can be filled; for any
// other, Epic fills ID and DisplayName only. A string Epic gives as null is
// empty here.
type StoreAccount struct {
	ID                string `json:"id"`
	DisplayName       string `json:"displayName"`
	Email             string `json:"email"`
	Country           string `json:"country"`
	Name              string `json:"name"`
	LastName          string `json:"lastName"`
	PreferredLanguage string `json:"preferredLanguage"`
	TFAEnabled        *bool  `json:"tfaEnabled"`
	EmailVerified     *bool  `json:"emailVerified"`
	// ExternalAuths are the accounts at other companies linked to this one.
	ExternalAuths []ExternalAuth `json:"externalAuths"`
}

// ExternalAuth is an account at another company linked to an Epic account.
type ExternalAuth struct {
	Type                string           `json:"type"`
	ExternalAuthID      string           `json:"externalAuthId"`
	ExternalAuthIDType  string           `json:"externalAuthIdType"`
	AccountID           string           `json:"accountId"`
	ExternalDisplayName string           `json:"externalDisplayName"`
	AuthIDs             []ExternalAuthID `json:"authIds"`
}

// ExternalAuthID is one id of an [ExternalAuth].
type ExternalAuthID struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

const storeAccountSelection = "id displayName email country name lastName preferredLanguage tfaEnabled emailVerified " +
	"externalAuths { type externalAuthId externalAuthIdType accountId externalDisplayName authIds { id type } }"

// MyAccount reads what the store says about the signed-in player's account.
func (c *Client) MyAccount(ctx context.Context, s SignIn) (StoreAccount, error) {
	const query = "query { Account { myAccount { " + storeAccountSelection + " } } }"
	var data struct {
		Account struct {
			MyAccount StoreAccount `json:"myAccount"`
		} `json:"Account"`
	}
	if err := c.graphql(ctx, s, "my account", query, nil, &data); err != nil {
		return StoreAccount{}, err
	}
	return data.Account.MyAccount, nil
}

// Accounts reads the display names of any accounts, by account id: Epic
// fills only ID and DisplayName for an account that is not the asker's. It
// needs no sign-in.
func (c *Client) Accounts(ctx context.Context, s SignIn, accountIDs []string) ([]StoreAccount, error) {
	const query = "query ($ids: [String]!) { Account { accounts(accountIds: $ids) { " + storeAccountSelection + " } } }"
	var data struct {
		Account struct {
			Accounts []StoreAccount `json:"accounts"`
		} `json:"Account"`
	}
	if err := c.graphql(ctx, s, "accounts", query, map[string]any{"ids": accountIDs}, &data); err != nil {
		return nil, err
	}
	return data.Account.Accounts, nil
}
