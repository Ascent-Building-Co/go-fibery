package fibery

import "golang.org/x/oauth2"

// OAuthEndpoint is Fibery's OAuth 2.0 authorization server, for an
// oauth2.Config. Clients authenticate to the token endpoint with HTTP Basic.
// Register the application under Settings → OAuth Applications; it works only
// in the workspace that registered it.
//
//	conf := &oauth2.Config{
//		ClientID:     id,
//		ClientSecret: secret,
//		RedirectURL:  "https://example.com/fibery/callback",
//		Scopes:       []string{fibery.ScopeOffline},
//		Endpoint:     fibery.OAuthEndpoint,
//	}
//	tok, err := conf.Exchange(ctx, code)
//	c := fibery.New("my.fibery.io", "", fibery.WithTokenSource(conf.TokenSource(ctx, tok)))
var OAuthEndpoint = oauth2.Endpoint{
	AuthURL:   "https://auth.fibery.io/oauth2/auth",
	TokenURL:  "https://auth.fibery.io/oauth2/token",
	AuthStyle: oauth2.AuthStyleInHeader,
}

// OAuth scopes. Fibery has no finer scopes: an access token carries the
// permissions of the user who authorized it.
const (
	// ScopeOpenID adds an ID token with the user's identity.
	ScopeOpenID = "openid"
	// ScopeOffline adds a refresh token, which a TokenSource needs to renew
	// expired access tokens.
	ScopeOffline = "offline"
)
