# Complete translations in existing catalogs

## Why

The German, French, Brazilian Portuguese and Hebrew catalogs each lacked about 55 of the 369 messages, so parts of the app frame and record pages showed English. The check that reports missing keys was switched off, because every language was marked partial.

## What Changes

Fill the four catalogs, make object terms consistent within each language, mark the four languages complete so the existing validator enforces them, and add a web test that compares every catalog's keys and placeholders with en_US.

## Impact

Only `locales/` and one web test change. No API, storage or Go code changes. A new en_US key now needs its four translations in the same change. The [compatibility record](../../../docs/compat/plan-55-translations.md) gives the observation, the decisions D55-01 to D55-10 and the gaps G55-01 to G55-06.
