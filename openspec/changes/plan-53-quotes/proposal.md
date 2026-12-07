# Quotes and quote syncing

## Why

A seller sends a customer several price offers for one deal. Salesforce models each as a quote on the opportunity, with its own line items and totals, and lets one quote at a time mirror the opportunity's products and Amount.

## What Changes

Add Quote and QuoteLineItem, with stored totals kept exact in the write transaction, copying of the opportunity's products into a new quote, and two-way syncing through `Opportunity.SyncedQuoteId`. Quotes and their lines follow the opportunity's access. Expose them through the API, SOQL, search, the app and the unmodified clients.

## Impact

New and upgraded tenants need catalog, storage, permissions and layouts. Plan 39 behaviour is unchanged for opportunities without a synced quote. Quote PDFs and email, contracts, orders, approvals and multi-currency are outside this change. The [compatibility record](../../../docs/compat/plan-53-quotes.md) gives the documentation review (no org was observed), the decisions D53-01 to D53-13 and the gaps G53-01 to G53-08.
