# Change: plan-124-openid-sign-in

## Why

Teams want people to sign in with the account they already have, and to add and remove access in one place.

## What Changes

The sign-in page offers an organization's OpenID Connect providers next to the password form. An operator adds them with `salescompel auth-provider`. Users get Salesforce's `FederationIdentifier` field, which links them to their account at the provider. The [compatibility record](../../../docs/compat/plan-124-openid-sign-in.md) holds decisions D124-01…09 and gaps G124-01…05.

## Capabilities

### New Capabilities

- `sign-in-providers` signs existing users in with an OpenID Connect provider.

## Impact

Adds `internal/oidc` and the libraries `go-oidc`, `oauth2` and `go-jose`. Changes `internal/platform` (sign-in page, callback, providers), `internal/load` (keeps Federation IDs) and `cmd/salescompel`. Two migrations (their numbers taken at merge time) add the user field, `public.auth_providers` and columns of `public.oauth_requests`.
