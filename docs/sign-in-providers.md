# Sign in with zeroauthy or another provider

People can sign in to SalesCompel with an account they already have at an
OpenID Connect provider, such as [zeroauthy](https://github.com/occupysaas/zeroauthy).
The sign-in page then has a "Sign in with …" button next to the password form.

- **No accounts are created.** You create the user in SalesCompel first and
  give them a Federation ID. A person without one can't get in, even with a
  valid account at the provider.
- **A provider belongs to one organization.** It can't sign anyone in to
  another one.
- **Passwords keep working.** They are the way in when the provider is down.
- SAML isn't supported.

## Set up zeroauthy

The example uses these addresses. Replace them with yours.

| | Example |
| --- | --- |
| SalesCompel's public URL | `https://sales.example.com` |
| zeroauthy tenant | `https://sales-auth.example.com` |
| Provider name in SalesCompel | `zeroauthy` |
| Organization | `00D000000000001AAA` |

### 1. Give the tenant an address

zeroauthy picks the tenant by the address, so each tenant needs its own.
Point a DNS record for `sales-auth.example.com` at your zeroauthy server. You
don't need another domain name; a subdomain will do.

### 2. Add the tenant and the client

In zeroauthy's seed file:

```yaml
tenants:
  - name: salescompel
    friendly_name: SalesCompel
    domains: ["sales-auth.example.com"]
    connections:
      - name: email            # signs people in with a code sent by email
        strategy: email
        enabled_clients: [salescompel]
    clients:
      - client_id: salescompel
        name: SalesCompel
        app_type: regular_web
        client_secret: "<a long random value>"
        token_endpoint_auth_method: client_secret_post
        grant_types: [authorization_code]
        callbacks: ["https://sales.example.com/services/authcallback/zeroauthy"]
```

Codes by email need a working [email setup](https://github.com/occupysaas/zeroauthy/blob/main/docs/email.md)
in zeroauthy. `openssl rand -hex 32` makes a good secret. You can also create the client in
zeroauthy's console: a regular web application with this callback.

The last part of the callback is the provider's name in SalesCompel. The whole
address must match exactly.

### 3. Add the provider to SalesCompel

These commands use the operator URL (`MIGRATION_DATABASE_URL`):

```sh
salescompel auth-provider set --tenant 00D000000000001AAA --name zeroauthy \
  --label zeroauthy --issuer https://sales-auth.example.com/ \
  --client-id salescompel --match email
salescompel auth-provider check --tenant 00D000000000001AAA --name zeroauthy
```

`--label` is the text after "Sign in with". `check` reads the provider's
settings and keys. It can't test the client ID, the secret or the callback;
only a sign-in can.

### 4. Give the server the secret

Set it in the environment of `salescompel serve`, then restart the server:

```sh
SALESCOMPEL_AUTH_SECRET_ZEROAUTHY=<the client secret>
```

The name is the provider's in capitals, with `_` for `-`. The secret is never
stored in the database. The server's log says `sign-in provider zeroauthy: on`,
or `off` with the variable that is missing.

With Docker Compose, a line in `.env` isn't enough, because `compose.yaml`
passes on only the variables it names. Add this one to the `server` service:

```yaml
    environment:
      SALESCOMPEL_AUTH_SECRET_ZEROAUTHY: ${SALESCOMPEL_AUTH_SECRET_ZEROAUTHY}
```

### 5. Link the users

A user's Federation ID says who they are at the provider. With `--match email`
it is their email address there. Set it in one of these ways:

- in the app or over the API, in the user's `FederationIdentifier` field;
- with a command, for example for the first administrator:

  ```sh
  SALESCOMPEL_USERNAME=ada@example.com SALESCOMPEL_FEDERATION_ID=ada@example.com \
    salescompel user set-federation-id
  ```

Users moved from Salesforce keep the ID they had there. Make sure that it is
the one your provider sends.

### 6. Try it

Open SalesCompel in a private window and press the button. If it fails, look
at the server's log: the page never says why.

## Match by email or by ID

| `--match` | Compares the Federation ID with | Use it when |
| --- | --- | --- |
| `email` | the verified email address, in any case | you control who gets which address |
| `sub` (default) | the provider's own ID for the account, exactly | addresses may be given to someone else later |

With `email`, whoever holds the address at the provider gets in. If a person
leaves and their address goes to someone new, that person can sign in as them.
Deactivate users who leave, or use `sub`. In zeroauthy, the `sub` is the user ID
shown in the console, such as `auth0|…`.

## Good to know

- **Write the issuer exactly as the provider does.** zeroauthy's and Auth0's
  end in `/`. Without it, `check` says that the issuer "did not match".
- **The email address must be verified.** With `--match email`, an account whose
  `email_verified` isn't true is refused. This matters for zeroauthy password
  accounts, which start unverified.
- **The Federation ID isn't the username.** They often look the same, but only
  the Federation ID counts here.
- **Two users can't share a Federation ID,** also not in another case.
- **Open sign-up at the provider is safe for SalesCompel.** Someone who makes an
  account there still needs a user here.
- **Signing out of SalesCompel doesn't sign out of the provider.** The next
  press on the button may let the person straight back in. On a shared
  computer, sign out of both.
- **Blocking someone at the provider doesn't end their SalesCompel session.** To
  stop access at once, deactivate the user in SalesCompel.
- **SalesCompel doesn't ask for a second factor after the provider.** Turn it on
  at the provider.
- **Passwords can't be turned off.** Keep them long, also for people who only
  use the button.
- **A changed secret needs a restart.** Other changes, such as `disable`, count
  at once.
- **Provider names are unique on the whole server,** because each has one
  variable.
- **The server itself calls the provider,** so it needs to reach it over HTTPS.
  Plain HTTP works only for a provider on the same machine. If the provider's
  certificate comes from your own authority, add that authority to the
  system's trusted certificates.
- **The server's clock must be right,** or valid sign-ins look expired.
- **A callback on `localhost`** makes zeroauthy ask people to confirm it. For a
  test tenant, set `skip_non_verifiable_callback_uri_confirmation_prompt: true`.

## When it doesn't work

| What you see | Cause |
| --- | --- |
| No button | The secret's variable is missing (see the log), the provider is disabled, or the application belongs to another organization |
| "This way to sign in isn't available right now" | The server can't reach the issuer, or the issuer is wrong. Run `auth-provider check` |
| An error page at zeroauthy about the callback | The callback registered there differs. Compare it letter by letter, also `http` and `https` |
| "The sign-in didn't work" | See the log |

The log has one line for each refused sign-in, `sign-in with zeroauthy
refused:` and the reason. A failure before the person leaves for the provider
starts with `sign-in with zeroauthy failed:`. The log never holds the person's
address.

| Reason | What to do |
| --- | --- |
| `the provider did not accept the client ID or secret` | Compare both with the provider's. Restart after a change |
| `the provider did not accept the code` | Try again. If it stays, compare the callback |
| `no active user has this Federation ID` | Set the user's Federation ID, or activate them. With `sub`, check that you didn't enter an email address |
| `the provider has not verified the email address` | Verify it at the provider |
| `the ID token does not say who signed in` | The provider sent no address. Use `sub`, or let the client read `email` |
| `the ID token has expired` | Check the server's clock |

If there is no line at all, the sign-in took more than ten minutes, was
finished in another browser, or its page was loaded twice. Start again, in one
tab. A page about too many requests means that the address must wait; the log
then says `throttle`.

## Other providers

Any provider works that has OpenID Connect discovery, the authorization code
flow with PKCE, and ID tokens signed with RS256, PS256 or ES256. The client
secret may go in the header or in the form; SalesCompel tries both. Only
zeroauthy is tested on every change.

## Manage providers

Every command needs `--tenant`, and all but `list` need `--name`.

| Command | What it does |
| --- | --- |
| `auth-provider list` | Shows the organization's providers |
| `auth-provider set` | Changes one, with all its options again |
| `auth-provider disable`, `enable` | Takes the button away, or brings it back |
| `auth-provider remove` | Deletes the provider. Users keep their Federation IDs |

Decisions and gaps are in the [Plan 124 record](compat/plan-124-openid-sign-in.md).
