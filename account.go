package epicgames

import (
	"context"
	"encoding/json"
	"errors"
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
		signIn:  s,
		needs:   needsSignIn,
	}, &a)
	if err != nil {
		return AccountLookup{}, err
	}
	return a, nil
}

// StoreAccount is the signed-in player's own account as the store's GraphQL
// service gives it. A string Epic gives as null is empty here.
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
//
// The account is given whole or not at all: when the store sends errors, the
// call returns the error alone, never [ErrPartial]. Epic has not been seen to
// fail for part of an account, and an empty field already means that Epic
// holds nothing there.
func (c *Client) MyAccount(ctx context.Context, s SignIn) (StoreAccount, error) {
	const name = "my account"
	const query = "query { Account { myAccount { " + storeAccountSelection + " } } }"
	var data struct {
		Account struct {
			MyAccount *StoreAccount `json:"myAccount"`
		} `json:"Account"`
	}
	entries, err := c.graphql(ctx, call{name: name, signIn: s, needs: needsSignIn}, query, nil, &data)
	if err != nil {
		return StoreAccount{}, err
	}
	if len(entries) > 0 {
		// Nothing is kept of an account that came with errors.
		return StoreAccount{}, outcome(name, entries, false, nil)
	}
	if data.Account.MyAccount == nil {
		return StoreAccount{}, unexpectedAnswer(ServiceStore, name, errors.New("the answer has no account and no error"))
	}
	return *data.Account.MyAccount, nil
}

// AccountName is an account's id and the name it shows to others.
type AccountName struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// Accounts reads the display names of any accounts, by account id. It needs
// no sign-in. What else the store holds about an account it gives to the
// account's own player only: see [Client.MyAccount].
//
// An id Epic has no account for is left out of the list, without an error.
// When the store does send errors, the call returns the error alone, never
// [ErrPartial]: Epic has not been seen to fail for some of the accounts.
func (c *Client) Accounts(ctx context.Context, s SignIn, accountIDs []string) ([]AccountName, error) {
	const name = "accounts"
	const query = "query ($ids: [String]!) { Account { accounts(accountIds: $ids) { id displayName } } }"
	var data struct {
		Account struct {
			Accounts []AccountName `json:"accounts"`
		} `json:"Account"`
	}
	entries, err := c.graphql(ctx, call{name: name, signIn: s, needs: needsNothing}, query, map[string]any{"ids": accountIDs}, &data)
	if err != nil {
		return nil, err
	}
	if len(entries) > 0 {
		// Nothing is kept of a list that came with errors.
		return nil, outcome(name, entries, false, nil)
	}
	return data.Account.Accounts, nil
}
