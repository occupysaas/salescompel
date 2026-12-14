# Localized error messages in the app

## Why

When a request fails, most banners and field errors in the app show the server's raw error code, such as `FIELD_INTEGRITY_EXCEPTION`, instead of a sentence in the user's language (G36-05).

## What Changes

Map each error code the app can receive to a sentence in the message catalogs, in en_US, de, fr, pt_BR and iw. Use the mapping in every form banner and inline field error. Fall back to one generic sentence, with the code, for a code the catalogs don't know.

## Impact

The web app and the catalogs only. The API and its English messages don't change. The list of codes, the places changed, decisions and gaps are in the [compatibility record](../../../docs/compat/plan-59-localized-errors.md).
