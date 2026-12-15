# Idlang digital bookstore

Migration 19 leaves every existing library record free. Deploy the Go service before the web client. Older backends ignore pricing fields and must never serve a database with paid titles. Back up the database before upgrading. If checkout needs to stop, disable the seller mapping and keep the upgraded file handler and payment verification running.

## Operator setup

Use a dedicated test database with Paystack test credentials. Test purchases grant access in that database. Never use test keys or test transactions in the production database. Keep secrets in the backend service settings only.

| Backend variable | Value |
| --- | --- |
| PAYSTACK_SECRET_KEY | Paystack secret for this environment |
| BOOK_CALLBACK_URL | Full frontend return URL including the library view. Defaults to https://www.idlang.com.ng/?view=library |
| BOOK_PLATFORM_PERCENT | Agreed whole percentage from 1 to 99 retained by Idlang. There is no default. |
| BOOK_SELLERS_JSON | JSON object mapping Idlang user IDs to verified Paystack subaccount codes, for example `{"user_example":"ACCT_example"}` |

1. Confirm the seller's identity, distribution rights, payout account and fee agreement. Create and verify the subaccount in the Paystack dashboard. Match its code to the immutable seller ID shown in the admin review queue. Independently check this mapping before publishing. The app does not verify bank ownership.
2. Configure the backend settings and restart the service. Set Paystack's webhook URL to the backend's `/api/store/webhook`, for example https://idlang-backend.onrender.com/api/store/webhook. This integration uses the secret-key x-paystack-signature header. Subscribe to charge success, processed refunds and disputes. Use a dedicated endpoint or route these events from the existing integration.
3. In E-Library, choose Publish or sell and enable Sell this digital book. Enter a price in whole naira, a public excerpt and a description. Upload a PDF, EPUB or text document up to 25 MB. Submit it for independent review. Paid books use all rights reserved. A second reviewer must approve the title. Missing payout settings block publication and checkout.
4. With a separate buyer account, preview a title and purchase through hosted checkout. Verify the seller split and payment in the Paystack test dashboard, access from My purchases after signing in again, and one sale in My listings. Confirm that closing the payment tab still grants access via the webhook. Test an unsuccessful payment and a reversal before going live.
5. Repeat configuration with live subaccounts and keys on a separate production database after confirming the commission and policy for disputes, refunds and removed titles.

## Reconciliation

The backend sends amounts in kobo. It assigns the platform fee to the main account, which bears gateway charges. The seller receives the remainder via Paystack split settlement. My listings shows the seller share of verified sales, not confirmation of bank settlement. Reconcile settlements in Paystack. Changing the percentage applies to new checkouts, including existing listings. Get seller agreement first.

The application grants access only after server verification. A pending checkout reuses the saved payment link. A return to the library can retry verification. Signed events trigger another check. A verified reversed status removes access. Check unresolved payments, delayed refunds and disputed orders against Paystack manually. This version does not issue refunds, automate seller onboarding or provide DRM. Readers can save purchased files. Administrative removal blocks further downloads, including prior buyers.

Provider references: [split payments](https://paystack.com/docs/payments/split-payments/), [verification](https://paystack.com/docs/payments/verify-payments/), [webhooks](https://paystack.com/docs/payments/webhooks/).
