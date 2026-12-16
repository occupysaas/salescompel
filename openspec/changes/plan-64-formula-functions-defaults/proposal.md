# Default-value formulas, globals and remaining functions

## Why

Real orgs use default-value formulas, the `$User`-style globals and functions the formula engine refuses (`INCLUDES`, `REGEX`, `HYPERLINK`, `IMAGE`, `VLOOKUP`, `CURRENCYRATE`). Each one keeps a formula stored, not enforced, and the dry run reports it as a blocker.

## What Changes

Add a default-value context to the formula engine, the globals `$User`, `$Profile`, `$UserRole`, `$Organization` and `$System.OriginDateTime`, and the six functions in the contexts the documentation allows. Store a default formula on a field, apply it on every create path for fields the request does not name, describe it, deploy and retrieve it, and pre-fill it in the app's new-record form through a new `defaultValues` endpoint. The web app renders HYPERLINK and IMAGE values as links and images only for safe URL schemes.

Out, recorded as gaps: `GEOLOCATION`, `DISTANCE`, `TIMEVALUE`, Time defaults, `$Setup`, `$Label`, `$Permission`, `$Api`, `$ObjectType` outside `VLOOKUP`, and paths below a global.

## Impact

No migration: the default formula is an optional property of the stored field definition, so existing definitions read as before. A server older than this change can't read a definition that carries it. New endpoint `GET candidate/sobjects/{object}/defaultValues`. The reference review, decisions and gaps are in the [compatibility record](../../../docs/compat/plan-64-formula-functions-defaults.md).
